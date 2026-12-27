package test

import (
	"go/ast"
	"go/parser"
	"go/token"
	"io/fs"
	"path/filepath"
	"strings"
	"testing"
)

// TestNoNetworkCallsInsideDBTransactions enforces the repository rule:
// never invoke outbound RPC/HTTP/Redis/Kafka calls while holding an open DB transaction.
func TestNoNetworkCallsInsideDBTransactions(t *testing.T) {
	fset := token.NewFileSet()
	txHelpers := map[string]bool{
		"transact":      true,
		"withOrder":     true,
		"finish":        true,
		"writeTx":       true,
		"WithTx":        true,
		"WithTxTimeout": true,
	}
	forbiddenReceivers := map[string]bool{
		"payments": true,
		"pharmacy": true,
		"http":     true,
		"Record":   true,
		"Billing":  true,
		"Pharmacy": true,
		"Engine":   true,
		"Events":   true,
		"Sessions": true,
		"Locks":    true,
		"Queue":    true,
	}
	forbiddenMethods := map[string]bool{
		"PublishConsultEvent":  true,
		"SyncAfterCommit":      true,
		"ProduceSync":          true,
		"DispenseDrugs":        true,
		"CancelDispense":       true,
		"ConfirmPickup":        true,
		"QueryDrugSpecs":       true,
		"CreateAndSettleOrder": true,
	}

	checkBlock := func(file string, node ast.Node, scope string) {
		ast.Inspect(node, func(n ast.Node) bool {
			call, ok := n.(*ast.CallExpr)
			if !ok {
				return true
			}
			sel, ok := call.Fun.(*ast.SelectorExpr)
			if !ok {
				return true
			}
			method := sel.Sel.Name
			if forbiddenMethods[method] {
				pos := fset.Position(call.Pos())
				t.Errorf("%s:%d: forbidden network call .%s() inside DB transaction (%s)", file, pos.Line, method, scope)
				return true
			}
			// Match x.payments.Charge(...) or payments.Charge(...) or http.DefaultClient.Do(...)
			if recv := selectorHead(sel.X); forbiddenReceivers[recv] {
				pos := fset.Position(call.Pos())
				t.Errorf("%s:%d: forbidden network call %s.%s() inside DB transaction (%s)", file, pos.Line, recv, method, scope)
			}
			return true
		})
	}

	for _, root := range []string{"../service", "../internal"} {
		err := filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
			if err != nil {
				return err
			}
			if d.IsDir() || !strings.HasSuffix(path, ".go") || strings.HasSuffix(path, "_test.go") {
				return nil
			}
			f, err := parser.ParseFile(fset, path, nil, 0)
			if err != nil {
				return err
			}
			rel := filepath.ToSlash(strings.TrimPrefix(path, "../"))
			for _, decl := range f.Decls {
				fn, ok := decl.(*ast.FuncDecl)
				if !ok || fn.Body == nil {
					continue
				}
				// 1. Any function accepting *sql.Tx or *sqlx.Tx runs inside an open transaction.
				if takesSQLTx(fn.Type.Params) {
					checkBlock(rel, fn.Body, "func "+fn.Name.Name+"(*Tx)")
				}
				// 2. Any closure passed to transact/withOrder/finish/writeTx runs inside an open transaction.
				ast.Inspect(fn.Body, func(n ast.Node) bool {
					call, ok := n.(*ast.CallExpr)
					if !ok {
						return true
					}
					sel, ok := call.Fun.(*ast.SelectorExpr)
					if !ok || !txHelpers[sel.Sel.Name] {
						return true
					}
					for _, arg := range call.Args {
						if lit, ok := arg.(*ast.FuncLit); ok {
							checkBlock(rel, lit.Body, fn.Name.Name+" -> "+sel.Sel.Name)
						}
					}
					return true
				})
				// 3. Any function directly calling BeginTx/BeginTxx must not call network ops before Commit.
				checkDirectTxRegion(rel, fn, checkBlock)
			}
			return nil
		})
		if err != nil {
			t.Fatal(err)
		}
	}
}

func selectorHead(expr ast.Expr) string {
	switch v := expr.(type) {
	case *ast.Ident:
		return v.Name
	case *ast.SelectorExpr:
		if v.Sel.Name == "DefaultClient" {
			return selectorHead(v.X)
		}
		return v.Sel.Name
	default:
		return ""
	}
}

func takesSQLTx(params *ast.FieldList) bool {
	if params == nil {
		return false
	}
	for _, field := range params.List {
		star, ok := field.Type.(*ast.StarExpr)
		if !ok {
			continue
		}
		sel, ok := star.X.(*ast.SelectorExpr)
		if !ok {
			continue
		}
		if pkg, ok := sel.X.(*ast.Ident); ok && (pkg.Name == "sql" || pkg.Name == "sqlx") && sel.Sel.Name == "Tx" {
			return true
		}
	}
	return false
}

func checkDirectTxRegion(file string, fn *ast.FuncDecl, check func(string, ast.Node, string)) {
	inTx := false
	for _, stmt := range fn.Body.List {
		if containsCall(stmt, "BeginTx") || containsCall(stmt, "BeginTxx") {
			inTx = true
			continue
		}
		if !inTx {
			continue
		}
		if containsCall(stmt, "Commit") {
			check(file, stmt, fn.Name.Name+" (before Commit)")
			inTx = false
			continue
		}
		check(file, stmt, fn.Name.Name+" (open BeginTx)")
	}
}

func containsCall(node ast.Node, method string) bool {
	found := false
	ast.Inspect(node, func(n ast.Node) bool {
		if found {
			return false
		}
		call, ok := n.(*ast.CallExpr)
		if !ok {
			return true
		}
		if sel, ok := call.Fun.(*ast.SelectorExpr); ok && sel.Sel.Name == method {
			found = true
			return false
		}
		return true
	})
	return found
}
