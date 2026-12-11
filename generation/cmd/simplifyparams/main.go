// Command simplifyparams replaces optional primitive query parameters generated
// by ogen with plain values. Zero values mean that the parameter is omitted.
package main

import (
	"bytes"
	"fmt"
	"go/ast"
	"go/format"
	"go/parser"
	"go/token"
	"os"
	"path/filepath"
	"strconv"
)

type parameterFieldKey struct{ structName, field string }
type optionalField struct {
	field             *ast.Field
	primitiveType     string
	rewrittenEncoders int
}

func main() {
	if len(os.Args) != 2 {
		fmt.Fprintln(os.Stderr, "usage: simplifyparams <generated package directory>")
		os.Exit(2)
	}
	if err := run(os.Args[1]); err != nil {
		fmt.Fprintln(os.Stderr, "simplifyparams:", err)
		os.Exit(1)
	}
}

func run(directory string) error {
	fileSet := token.NewFileSet()
	parametersPath := filepath.Join(directory, "oas_parameters_gen.go")
	clientPath := filepath.Join(directory, "oas_client_gen.go")
	parametersFile, err := parser.ParseFile(fileSet, parametersPath, nil, parser.ParseComments)
	if err != nil {
		return err
	}
	clientFile, err := parser.ParseFile(fileSet, clientPath, nil, parser.ParseComments)
	if err != nil {
		return err
	}

	candidates := findOptionalFields(parametersFile)
	if err := simplifyQueryEncoders(clientFile, candidates); err != nil {
		return err
	}
	for _, candidate := range candidates {
		if candidate.rewrittenEncoders > 0 {
			candidate.field.Type = ast.NewIdent(candidate.primitiveType)
		}
	}
	return writeFiles(fileSet, parametersPath, parametersFile, clientPath, clientFile)
}

// findOptionalFields collects possible replacements; only query fields are changed later.
func findOptionalFields(parametersFile *ast.File) map[parameterFieldKey]*optionalField {
	candidates := map[parameterFieldKey]*optionalField{}
	for _, declaration := range parametersFile.Decls {
		generalDeclaration, ok := declaration.(*ast.GenDecl)
		if !ok {
			continue
		}
		for _, spec := range generalDeclaration.Specs {
			typeSpec, ok := spec.(*ast.TypeSpec)
			if !ok {
				continue
			}
			structType, ok := typeSpec.Type.(*ast.StructType)
			if !ok {
				continue
			}
			for _, structField := range structType.Fields.List {
				typeIdentifier, ok := structField.Type.(*ast.Ident)
				if !ok || len(structField.Names) != 1 {
					continue
				}
				primitiveType := ""
				switch typeIdentifier.Name {
				case "OptString":
					primitiveType = "string"
				case "OptInt":
					primitiveType = "int"
				}
				if primitiveType != "" {
					candidates[parameterFieldKey{typeSpec.Name.Name, structField.Names[0].Name}] = &optionalField{field: structField, primitiveType: primitiveType}
				}
			}
		}
	}
	return candidates
}

// simplifyQueryEncoders checks query encoders and accounts for every reference
// before changing field types. An unfamiliar encoder must not be silently skipped.
func simplifyQueryEncoders(clientFile *ast.File, candidates map[parameterFieldKey]*optionalField) error {
	totalReferences := map[parameterFieldKey]int{}
	matchedReferences := map[parameterFieldKey]int{}
	var inspectionError error
	for _, declaration := range clientFile.Decls {
		function, ok := declaration.(*ast.FuncDecl)
		if !ok || function.Body == nil {
			continue
		}
		parametersType := parameterType(function)
		if parametersType == "" {
			continue
		}
		for key, count := range fieldReferences(function.Body, parametersType, candidates) {
			totalReferences[key] += count
		}
		ast.Inspect(function.Body, func(node ast.Node) bool {
			if inspectionError != nil {
				return false
			}
			call, ok := node.(*ast.CallExpr)
			if !ok || !isQueryEncoder(call) {
				return true
			}
			references := fieldReferences(call.Args[1], parametersType, candidates)
			if len(references) == 0 {
				return true
			}
			key, matched := rewriteEncoder(call, parametersType, candidates)
			if !matched || len(references) != 1 || references[key] != 1 {
				inspectionError = fmt.Errorf("unsupported query encoding in %s", function.Name.Name)
				return false
			}
			matchedReferences[key]++
			candidates[key].rewrittenEncoders++
			return true
		})
		if inspectionError != nil {
			return inspectionError
		}
	}
	for key, count := range matchedReferences {
		if totalReferences[key] != count {
			return fmt.Errorf("unsupported references to %s.%s", key.structName, key.field)
		}
	}
	return nil
}

func parameterType(function *ast.FuncDecl) string {
	for _, parameter := range function.Type.Params.List {
		for _, name := range parameter.Names {
			if name.Name == "params" {
				if structName, ok := parameter.Type.(*ast.Ident); ok {
					return structName.Name
				}
			}
		}
	}
	return ""
}

func fieldReferences(node ast.Node, parametersType string, candidates map[parameterFieldKey]*optionalField) map[parameterFieldKey]int {
	references := map[parameterFieldKey]int{}
	ast.Inspect(node, func(node ast.Node) bool {
		selector, ok := node.(*ast.SelectorExpr)
		if !ok {
			return true
		}
		object, ok := selector.X.(*ast.Ident)
		if !ok || object.Name != "params" {
			return true
		}
		key := parameterFieldKey{parametersType, selector.Sel.Name}
		if candidates[key] != nil {
			references[key]++
		}
		return true
	})
	return references
}

func isQueryEncoder(call *ast.CallExpr) bool {
	selector, ok := call.Fun.(*ast.SelectorExpr)
	if !ok || selector.Sel.Name != "EncodeParam" || len(call.Args) != 2 {
		return false
	}
	receiver, ok := selector.X.(*ast.Ident)
	return ok && receiver.Name == "q"
}

// rewriteEncoder recognizes the ogen optional primitive encoding pattern and
// replaces Get() with a zero-value check. It returns false for any other shape.
func rewriteEncoder(call *ast.CallExpr, parametersType string, candidates map[parameterFieldKey]*optionalField) (parameterFieldKey, bool) {
	encoderFunction, ok := call.Args[1].(*ast.FuncLit)
	if !ok || len(encoderFunction.Body.List) != 2 {
		return parameterFieldKey{}, false
	}
	conditional, ok := encoderFunction.Body.List[0].(*ast.IfStmt)
	if !ok || conditional.Else != nil {
		return parameterFieldKey{}, false
	}
	assignment, ok := conditional.Init.(*ast.AssignStmt)
	if !ok || assignment.Tok != token.DEFINE || len(assignment.Lhs) != 2 || len(assignment.Rhs) != 1 {
		return parameterFieldKey{}, false
	}
	valueIdentifier, ok := assignment.Lhs[0].(*ast.Ident)
	if !ok || valueIdentifier.Name != "val" {
		return parameterFieldKey{}, false
	}
	setIdentifier, ok := assignment.Lhs[1].(*ast.Ident)
	if !ok || setIdentifier.Name != "ok" {
		return parameterFieldKey{}, false
	}
	conditionIdentifier, ok := conditional.Cond.(*ast.Ident)
	if !ok || conditionIdentifier.Name != "ok" {
		return parameterFieldKey{}, false
	}
	getCall, ok := assignment.Rhs[0].(*ast.CallExpr)
	if !ok || len(getCall.Args) != 0 {
		return parameterFieldKey{}, false
	}
	getMethod, ok := getCall.Fun.(*ast.SelectorExpr)
	if !ok || getMethod.Sel.Name != "Get" {
		return parameterFieldKey{}, false
	}
	field, ok := getMethod.X.(*ast.SelectorExpr)
	if !ok {
		return parameterFieldKey{}, false
	}
	fieldReceiver, ok := field.X.(*ast.Ident)
	if !ok || fieldReceiver.Name != "params" {
		return parameterFieldKey{}, false
	}
	key := parameterFieldKey{parametersType, field.Sel.Name}
	candidate := candidates[key]
	if candidate == nil {
		return parameterFieldKey{}, false
	}
	// Require the exact primitive encoder expression; do not rewrite arbitrary code.
	if len(conditional.Body.List) != 1 {
		return parameterFieldKey{}, false
	}
	returnStatement, ok := conditional.Body.List[0].(*ast.ReturnStmt)
	if !ok || len(returnStatement.Results) != 1 {
		return parameterFieldKey{}, false
	}
	encodeCall, ok := returnStatement.Results[0].(*ast.CallExpr)
	if !ok || len(encodeCall.Args) != 1 {
		return parameterFieldKey{}, false
	}
	encodeMethod, ok := encodeCall.Fun.(*ast.SelectorExpr)
	if !ok || encodeMethod.Sel.Name != "EncodeValue" {
		return parameterFieldKey{}, false
	}
	encoderReceiver, ok := encodeMethod.X.(*ast.Ident)
	if !ok || encoderReceiver.Name != "e" {
		return parameterFieldKey{}, false
	}
	conversionCall, ok := encodeCall.Args[0].(*ast.CallExpr)
	if !ok || len(conversionCall.Args) != 1 {
		return parameterFieldKey{}, false
	}
	conversionMethod, ok := conversionCall.Fun.(*ast.SelectorExpr)
	if !ok {
		return parameterFieldKey{}, false
	}
	conversionReceiver, ok := conversionMethod.X.(*ast.Ident)
	if !ok || conversionReceiver.Name != "conv" {
		return parameterFieldKey{}, false
	}
	expectedConversion := "IntToString"
	if candidate.primitiveType == "string" {
		expectedConversion = "StringToString"
	}
	if conversionMethod.Sel.Name != expectedConversion {
		return parameterFieldKey{}, false
	}
	conversionArgument, ok := conversionCall.Args[0].(*ast.Ident)
	if !ok || conversionArgument.Name != "val" {
		return parameterFieldKey{}, false
	}
	zeroValue := &ast.BasicLit{Kind: token.INT, Value: "0"}
	if candidate.primitiveType == "string" {
		zeroValue = &ast.BasicLit{Kind: token.STRING, Value: strconv.Quote("")}
	}
	conditional.Init = nil
	conditional.Cond = &ast.BinaryExpr{X: field, Op: token.NEQ, Y: zeroValue}
	conversionCall.Args[0] = &ast.SelectorExpr{X: ast.NewIdent("params"), Sel: ast.NewIdent(field.Sel.Name)}
	return key, true
}

func writeFiles(fileSet *token.FileSet, parametersPath string, parametersFile *ast.File, clientPath string, clientFile *ast.File) error {
	var formattedParameters, formattedClient bytes.Buffer
	if err := format.Node(&formattedParameters, fileSet, parametersFile); err != nil {
		return err
	}
	if err := format.Node(&formattedClient, fileSet, clientFile); err != nil {
		return err
	}
	if err := os.WriteFile(parametersPath, formattedParameters.Bytes(), 0644); err != nil {
		return err
	}
	return os.WriteFile(clientPath, formattedClient.Bytes(), 0644)
}
