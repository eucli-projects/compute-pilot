package core

import (
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

func corePkgDir(t *testing.T) string {
	t.Helper()
	_, file, _, ok := runtime.Caller(0)
	if !ok {
		t.Fatal("unable to locate caller path")
	}
	return filepath.Dir(file)
}

func isHTTPReqParam(expr ast.Expr) bool {
	star, ok := expr.(*ast.StarExpr)
	if !ok {
		return false
	}
	sel, ok := star.X.(*ast.SelectorExpr)
	if !ok {
		return false
	}
	id, ok := sel.X.(*ast.Ident)
	return ok && id.Name == "http" && sel.Sel.Name == "Request"
}

// findCoreLifecycleCouplingViolations parses a core HTTP/WS source file and forbids passing
// any HTTP request context (`<req>.Context()` or alias variable derived from it) into
// server-owned mutation/lifecycle methods (`Start`, `Stop`, `Invoke`, `InstallPlugin`).
func findCoreLifecycleCouplingViolations(filename string, src any) ([]string, error) {
	fset := token.NewFileSet()
	file, err := parser.ParseFile(fset, filename, src, 0)
	if err != nil {
		return nil, err
	}

	protectedCalls := map[string]bool{
		"Start":         true,
		"Stop":          true,
		"Invoke":        true,
		"InstallPlugin": true,
	}

	var violations []string
	inspectHandler := func(body *ast.BlockStmt, reqNames map[string]bool, label string) {
		if body == nil || len(reqNames) == 0 {
			return
		}
		// Track local variables initialized from `<req>.Context()` or `context.With*(<tainted>, ...)`
		taintedVars := map[string]bool{}
		isTaintedExpr := func(expr ast.Expr) bool {
			found := false
			ast.Inspect(expr, func(n ast.Node) bool {
				if found {
					return false
				}
				switch e := n.(type) {
				case *ast.CallExpr:
					if sel, ok := e.Fun.(*ast.SelectorExpr); ok && sel.Sel.Name == "Context" {
						if id, ok := sel.X.(*ast.Ident); ok && reqNames[id.Name] {
							found = true
							return false
						}
					}
				case *ast.Ident:
					if taintedVars[e.Name] {
						found = true
						return false
					}
				}
				return true
			})
			return found
		}

		// First pass: taint propagation for local ctx vars
		ast.Inspect(body, func(n ast.Node) bool {
			assign, ok := n.(*ast.AssignStmt)
			if !ok {
				return true
			}
			for i, rhs := range assign.Rhs {
				if isTaintedExpr(rhs) && i < len(assign.Lhs) {
					if id, ok := assign.Lhs[i].(*ast.Ident); ok && id.Name != "_" {
						taintedVars[id.Name] = true
					}
				}
			}
			return true
		})

		// Second pass: check every protected call
		ast.Inspect(body, func(n ast.Node) bool {
			call, ok := n.(*ast.CallExpr)
			if !ok || len(call.Args) == 0 {
				return true
			}
			sel, ok := call.Fun.(*ast.SelectorExpr)
			if !ok || !protectedCalls[sel.Sel.Name] {
				return true
			}
			if isTaintedExpr(call.Args[0]) {
				pos := fset.Position(call.Pos())
				violations = append(violations, fmt.Sprintf(
					"%s:%d: %s passes HTTP request context into server-owned lifecycle method %s() — MUST use detached server lifecycle context",
					pos.Filename, pos.Line, label, sel.Sel.Name,
				))
			}
			return true
		})
	}

	extractReqParams := func(fl *ast.FieldList) map[string]bool {
		out := map[string]bool{}
		if fl == nil {
			return out
		}
		for _, f := range fl.List {
			if !isHTTPReqParam(f.Type) {
				continue
			}
			for _, name := range f.Names {
				if name.Name != "" && name.Name != "_" {
					out[name.Name] = true
				}
			}
		}
		return out
	}

	ast.Inspect(file, func(n ast.Node) bool {
		switch fn := n.(type) {
		case *ast.FuncDecl:
			if reqs := extractReqParams(fn.Type.Params); len(reqs) > 0 {
				inspectHandler(fn.Body, reqs, "func "+fn.Name.Name)
			}
		case *ast.FuncLit:
			if reqs := extractReqParams(fn.Type.Params); len(reqs) > 0 {
				inspectHandler(fn.Body, reqs, "http handler closure")
			}
		}
		return true
	})

	return violations, nil
}

func TestStaticContract_CoreServerDetachesMutationsFromHTTPRequestContext(t *testing.T) {
	dir := corePkgDir(t)
	targets := []string{
		filepath.Join(dir, "server.go"),
		filepath.Join(dir, "ws_rpc.go"),
	}
	var all []string
	for _, p := range targets {
		v, err := findCoreLifecycleCouplingViolations(p, nil)
		if err != nil {
			t.Fatalf("parse %s failed: %v", p, err)
		}
		all = append(all, v...)
	}
	if len(all) > 0 {
		t.Fatalf("STATIC CORE LIFECYCLE CONTRACT VIOLATION(S):\n  - %s", strings.Join(all, "\n  - "))
	}
}

func TestStaticContract_ExternalPluginHTTPClientHasNoShortGlobalTimeout(t *testing.T) {
	dir := corePkgDir(t)
	extPath := filepath.Join(dir, "..", "plugin", "external.go")
	fset := token.NewFileSet()
	file, err := parser.ParseFile(fset, extPath, nil, 0)
	if err != nil {
		t.Fatalf("parse external.go failed: %v", err)
	}
	// Ensure ExternalPlugin's shared httpCli does not hardcode a non-zero Timeout
	// that would silently assassinate long-running actions (e.g. build-assets / bootstrap).
	var violations []string
	ast.Inspect(file, func(n ast.Node) bool {
		kv, ok := n.(*ast.KeyValueExpr)
		if !ok {
			return true
		}
		id, ok := kv.Key.(*ast.Ident)
		if !ok || id.Name != "httpCli" {
			return true
		}
		ast.Inspect(kv.Value, func(inner ast.Node) bool {
			ikv, ok := inner.(*ast.KeyValueExpr)
			if !ok {
				return true
			}
			if k, ok := ikv.Key.(*ast.Ident); ok && k.Name == "Timeout" {
				if lit, ok := ikv.Value.(*ast.BasicLit); !ok || lit.Value != "0" {
					pos := fset.Position(ikv.Pos())
					violations = append(violations, fmt.Sprintf(
						"%s:%d: ExternalPlugin.httpCli sets fixed non-zero Timeout — use Timeout: 0 and explicit per-operation context deadlines instead",
						pos.Filename, pos.Line,
					))
				}
			}
			return true
		})
		return true
	})
	if len(violations) > 0 {
		t.Fatalf("STATIC TRANSPORT CONTRACT VIOLATION(S):\n  - %s", strings.Join(violations, "\n  - "))
	}
}

// TestCoreStaticRulesSelfTest_MustCatchSyntheticViolations proves 100% real interception.
func TestCoreStaticRulesSelfTest_MustCatchSyntheticViolations(t *testing.T) {
	samples := []struct {
		name string
		src  string
	}{
		{
			name: "direct r.Context() into Start",
			src: `package core
import "net/http"
func (s *S) handleStart(w http.ResponseWriter, r *http.Request) {
	_, _ = s.backend.Start(r.Context(), req)
}`,
		},
		{
			name: "aliased req.Context() into Stop",
			src: `package core
import "net/http"
func (s *S) handleStop(w http.ResponseWriter, req *http.Request) {
	c := req.Context()
	_ = s.backend.Stop(c, stopReq)
}`,
		},
		{
			name: "derived context.WithTimeout(r.Context()) into InstallPlugin",
			src: `package core
import ("context"; "net/http"; "time")
func (s *S) handleInstall(w http.ResponseWriter, r *http.Request) {
	tctx, cancel := context.WithTimeout(r.Context(), time.Minute)
	defer cancel()
	_, _ = sb.InstallPlugin(tctx, "id", "")
}`,
		},
		{
			name: "direct r.Context() into Invoke",
			src: `package core
import "net/http"
func (s *S) handleAction(w http.ResponseWriter, r *http.Request) {
	_, _ = s.backend.Invoke(r.Context(), "build-assets", req)
}`,
		},
	}

	for _, tc := range samples {
		v, err := findCoreLifecycleCouplingViolations(tc.name+".go", tc.src)
		if err != nil {
			t.Fatalf("sample %s parse error: %v", tc.name, err)
		}
		if len(v) != 1 {
			t.Fatalf("AST scanner FAILED to catch synthetic violation %q: got %v", tc.name, v)
		}
	}
}
