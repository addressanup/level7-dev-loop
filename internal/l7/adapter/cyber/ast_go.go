package cyber

import (
	"go/ast"
	"go/parser"
	"go/token"
	"path/filepath"
	"strconv"
	"strings"

	"github.com/addressanup/level7-dev-loop/internal/l7/domain"
)

func scanGoAST(path string, data []byte) ([]domain.SecurityFinding, bool) {
	if !strings.EqualFold(filepath.Ext(path), ".go") {
		return nil, false
	}
	fset := token.NewFileSet()
	file, err := parser.ParseFile(fset, path, data, 0)
	if err != nil {
		return nil, false
	}
	findings := []domain.SecurityFinding{}

	execAliases := map[string]bool{}
	tlsAliases := map[string]bool{}
	osAliases := map[string]bool{}
	fmtAliases := map[string]bool{}
	hasNetHTTP := false
	textTemplateLine := 0

	for _, spec := range file.Imports {
		importPath, unquoteErr := strconv.Unquote(spec.Path.Value)
		if unquoteErr != nil {
			continue
		}
		alias := defaultImportAlias(importPath)
		if spec.Name != nil && spec.Name.Name != "" {
			alias = spec.Name.Name
		}
		line := fset.Position(spec.Pos()).Line
		switch importPath {
		case "os/exec":
			execAliases[alias] = true
		case "crypto/tls":
			tlsAliases[alias] = true
		case "os", "io/ioutil":
			osAliases[alias] = true
		case "fmt":
			fmtAliases[alias] = true
		case "net/http":
			hasNetHTTP = true
		case "text/template":
			textTemplateLine = line
		case "crypto/md5", "crypto/sha1", "crypto/des", "crypto/rc4":
			findings = append(findings, finding(
				path, line,
				"Weak cryptographic algorithm imported ("+importPath+")",
				"medium", "CWE-327", "go-ast:import:"+importPath,
				"Replace deprecated hash or cipher primitives with SHA-256/SHA-512, AEAD (AES-GCM/ChaCha20-Poly1305), or modern KDFs.",
				"cryptographic policy test rejects broken hash and cipher imports",
			))
		}
	}
	if hasNetHTTP && textTemplateLine > 0 {
		findings = append(findings, finding(
			path, textTemplateLine,
			"Unescaped text/template used alongside net/http",
			"medium", "CWE-79", "go-ast:text-template-http",
			"Use html/template for HTML responses so contextual auto-escaping prevents XSS.",
			"HTML response test confirms special characters are contextually escaped",
		))
	}

	ast.Inspect(file, func(node ast.Node) bool {
		switch current := node.(type) {
		case *ast.CallExpr:
			findings = append(findings, inspectGoCall(fset, path, current, execAliases, osAliases, fmtAliases)...)
		case *ast.CompositeLit:
			if isSelectorOf(current.Type, tlsAliases, "Config") {
				for _, element := range current.Elts {
					kv, ok := element.(*ast.KeyValueExpr)
					if !ok {
						continue
					}
					key, ok := kv.Key.(*ast.Ident)
					if ok && key.Name == "InsecureSkipVerify" && isBoolTrue(kv.Value) {
						findings = append(findings, finding(
							path, fset.Position(kv.Pos()).Line,
							"TLS certificate verification disabled",
							"high", "CWE-295", "go-ast:tls-insecure-skip-verify",
							"Use system or explicitly pinned trust roots and verify peer identity.",
							"invalid and attacker-controlled certificates are rejected",
						))
					}
				}
			}
		case *ast.AssignStmt:
			for index, lhs := range current.Lhs {
				if index >= len(current.Rhs) {
					break
				}
				sel, ok := lhs.(*ast.SelectorExpr)
				if ok && sel.Sel.Name == "InsecureSkipVerify" && isBoolTrue(current.Rhs[index]) {
					findings = append(findings, finding(
						path, fset.Position(lhs.Pos()).Line,
						"TLS certificate verification disabled",
						"high", "CWE-295", "go-ast:tls-insecure-skip-verify-assign",
						"Use system or explicitly pinned trust roots and verify peer identity.",
						"invalid and attacker-controlled certificates are rejected",
					))
				}
			}
		}
		return true
	})

	return findings, true
}

func inspectGoCall(fset *token.FileSet, path string, call *ast.CallExpr, execAliases, osAliases, fmtAliases map[string]bool) []domain.SecurityFinding {
	sel, ok := call.Fun.(*ast.SelectorExpr)
	if !ok {
		return nil
	}
	line := fset.Position(call.Pos()).Line
	results := []domain.SecurityFinding{}

	// 1. Shell command invocation: exec.Command / exec.CommandContext
	if isIdentIn(sel.X, execAliases) {
		var nameIdx, flagIdx int
		switch sel.Sel.Name {
		case "Command":
			nameIdx, flagIdx = 0, 1
		case "CommandContext":
			nameIdx, flagIdx = 1, 2
		default:
			nameIdx = -1
		}
		if nameIdx >= 0 && len(call.Args) > flagIdx {
			binary, okBin := stringLiteral(call.Args[nameIdx])
			flag, okFlag := stringLiteral(call.Args[flagIdx])
			if okBin && okFlag && isShellInvocation(binary, flag) {
				results = append(results, finding(
					path, line,
					"Shell command construction",
					"high", "CWE-78", "go-ast:exec-shell",
					"Replace shell composition with an exact executable and argv allowlist.",
					"adversarial metacharacters cannot alter argv",
				))
			}
		}
	}

	// 2. World-writable permissions in os.Chmod / os.WriteFile / os.OpenFile / os.Mkdir / os.MkdirAll
	if isIdentIn(sel.X, osAliases) {
		modeIdx := -1
		switch sel.Sel.Name {
		case "Chmod", "Mkdir", "MkdirAll":
			modeIdx = 1
		case "WriteFile", "OpenFile":
			modeIdx = 2
		}
		if modeIdx >= 0 && len(call.Args) > modeIdx {
			if mode, okMode := uintLiteral(call.Args[modeIdx]); okMode && mode&0o002 != 0 {
				results = append(results, finding(
					path, line,
					"World-writable file permission mode",
					"medium", "CWE-732", "go-ast:world-writable-mode",
					"Restrict file and directory permissions to owner-only or non-world-writable modes (0600/0700 or 0644/0755).",
					"filesystem permission test rejects world-writable mode bits",
				))
			}
		}
	}

	// 3. Dynamic SQL query construction: Query/QueryRow/Exec(+Context)
	queryIdx := -1
	switch sel.Sel.Name {
	case "Query", "QueryRow", "Exec":
		queryIdx = 0
	case "QueryContext", "QueryRowContext", "ExecContext":
		queryIdx = 1
	}
	if queryIdx >= 0 && len(call.Args) > queryIdx && isDynamicSQLQuery(call.Args[queryIdx], fmtAliases) {
		results = append(results, finding(
			path, line,
			"Dynamic SQL query constructed via string formatting or concatenation",
			"high", "CWE-89", "go-ast:sql-concat",
			"Use parameterized queries with bound placeholders instead of string concatenation or fmt.Sprintf.",
			"SQL injection payload remains bound data and does not alter query structure",
		))
	}

	return results
}

func isDynamicSQLQuery(expr ast.Expr, fmtAliases map[string]bool) bool {
	switch current := expr.(type) {
	case *ast.BinaryExpr:
		if current.Op != token.ADD {
			return false
		}
		hasSQL, hasDynamic := inspectBinarySQL(current)
		return hasSQL && hasDynamic
	case *ast.CallExpr:
		sel, ok := current.Fun.(*ast.SelectorExpr)
		if !ok || !isIdentIn(sel.X, fmtAliases) || sel.Sel.Name != "Sprintf" || len(current.Args) < 2 {
			return false
		}
		format, ok := stringLiteral(current.Args[0])
		return ok && containsSQLKeyword(format) && strings.Contains(format, "%")
	default:
		return false
	}
}

func inspectBinarySQL(expr ast.Expr) (hasSQL bool, hasDynamic bool) {
	switch current := expr.(type) {
	case *ast.BinaryExpr:
		if current.Op != token.ADD {
			return false, true
		}
		leftSQL, leftDyn := inspectBinarySQL(current.X)
		rightSQL, rightDyn := inspectBinarySQL(current.Y)
		return leftSQL || rightSQL, leftDyn || rightDyn
	case *ast.BasicLit:
		if current.Kind == token.STRING {
			if value, err := strconv.Unquote(current.Value); err == nil && containsSQLKeyword(value) {
				return true, false
			}
			return false, false
		}
		return false, true
	default:
		return false, true
	}
}

func containsSQLKeyword(value string) bool {
	upper := strings.ToUpper(strings.TrimSpace(value))
	for _, keyword := range []string{"SELECT ", "INSERT ", "UPDATE ", "DELETE ", "DROP ", "ALTER ", "WITH "} {
		if strings.HasPrefix(upper, keyword) || strings.Contains(upper, " "+keyword) {
			return true
		}
	}
	return false
}

func isShellInvocation(binary, flag string) bool {
	base := strings.ToLower(filepath.Base(binary))
	switch base {
	case "sh", "bash", "zsh", "dash", "ksh", "ash":
		return flag == "-c" || flag == "-lc" || flag == "-ec"
	case "cmd", "cmd.exe":
		return strings.EqualFold(flag, "/c")
	default:
		return false
	}
}

func defaultImportAlias(importPath string) string {
	slash := strings.LastIndex(importPath, "/")
	if slash >= 0 {
		return importPath[slash+1:]
	}
	return importPath
}

func isIdentIn(expr ast.Expr, aliases map[string]bool) bool {
	ident, ok := expr.(*ast.Ident)
	return ok && aliases[ident.Name]
}

func isSelectorOf(expr ast.Expr, aliases map[string]bool, name string) bool {
	sel, ok := expr.(*ast.SelectorExpr)
	return ok && sel.Sel.Name == name && isIdentIn(sel.X, aliases)
}

func isBoolTrue(expr ast.Expr) bool {
	ident, ok := expr.(*ast.Ident)
	return ok && ident.Name == "true"
}

func stringLiteral(expr ast.Expr) (string, bool) {
	lit, ok := expr.(*ast.BasicLit)
	if !ok || lit.Kind != token.STRING {
		return "", false
	}
	value, err := strconv.Unquote(lit.Value)
	if err != nil {
		return "", false
	}
	return value, true
}

func uintLiteral(expr ast.Expr) (uint64, bool) {
	lit, ok := expr.(*ast.BasicLit)
	if !ok || lit.Kind != token.INT {
		return 0, false
	}
	value, err := strconv.ParseUint(lit.Value, 0, 32)
	if err != nil {
		return 0, false
	}
	return value, true
}
