package i18n

import (
	"go/ast"
	"go/parser"
	"go/token"
	"io/fs"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"testing"
)

// Every message the Hub can show a user has a German translation. The test
// reads the literal messages out of the Go source; a new one either goes into
// the catalog (catalog_api.go) or, when only a broken or hostile client can
// cause it, onto the allow-list below.

// messageFuncs maps a helper to the argument that is its message; -1 is the
// last one.
var messageFuncs = map[string]int{
	"BadRequest": 0, "NotFound": 0, "Forbidden": 0, "Unauthorized": 0, "Conflict": 0,
	"E": -1, "Errorf": 2, "apiErr": -1, "notConfigured": 0, "tooLarge": 0, "providerErr": 1,
	"badCmd": 0, "fail": -1, "notFoundCmd": 0, "permanentf": 0, "setFlowStatus": -1, "verr": 1, "errf": 0, "warn": 0, "skipf": 0,
}

// developerOnly matches messages about malformed requests: field names, wrong
// types, internal protocol. The apps never cause them.
var developerOnly = regexp.MustCompile(`^(` + strings.Join([]string{
	`%s`, `%v`, `%s\.%s %v`, `%s: %s`, ` .*`,
	`password, imap and smtp settings are required`, `provider "microsoft" and refreshToken are required`,
	`keys\.p256dh and keys\.auth are required`, `bad or stale signature`, `login rejected`,
	`[a-z][A-Za-z.]*( and [a-zA-Z]+)? (is|are) required`,
	`(kind|mode|match|platform|provider|client|role|plan|view|sort|order|unit|format|response|decision|placement|delegation|registration|screening|channel|signaturePlacement|remote|thumb|limit|offset|cursor) must be .*`,
	`[a-z][A-Za-z.%]* must (be|use) .*`,
	`A https sessionUrl and token are required`,
	`from must be %q or %q`,
	`Days are 0 \(Sunday\) to 6 \(Saturday\)`,
	`Invalid (JSON.*|id.*|cursor|limit|followUpAt|sendAt|receiptState|flagColor|flagDueAt|notify value|replyMode %q|category %q|attachment id %q|draft|tenant|%s: use an ISO date and time)`,
	`draft\.id must be a draft id`,
	`messageIdHeaders contains an invalid value`,
	`Too many (commands in one batch.*|messageIdHeaders.*|updates.*)`,
	`Unsupported (command type %q|node %T)`,
	`Unknown (command|outcome %q|kind %q|status %q|format %q|attachment kind %q|view %q|filter %q.*)`,
	`unknown status %q`, `limits must not be negative`,
	`Request body .*`, `Couldn't read the request body`, `Malformed (multipart body|upload)`,
	`Send the file as multipart/form-data`, `Expected a multipart/form-data body with a "file" field`,
	`Missing "file" field`, `"signature" must be "picture" or "handwriting"`,
	`Missing X-.* header`, `Unexpected Host header`, `invalid form`, `unreadable body`, `bad .*`,
	`Invalid local engine token`, `The first message must be .*`, `Authentication timed out`,
	`sealed.*`, `publicKey .*`, `unsupported key derivation parameters`,
	`updates must be an array`, `quickStep must be an object`, `codeChallenge.*`, `redirectUri .*`,
	`state is too long`, `App sign-in is confirmed in the browser\.`,
	`Send \.eml files with POST .*`, `Send mbox data with PUT .*`, `offset must be .*`,
	`mailboxId must come first`, `file or uploadId is required`, `send is required`,
	`Not the Postern\+ service`, `forbidden`,
	`%s must be a (boolean|date or null|timestamp or null)`, `%s is required`, `Command id is required`,
	`Unknown command type %s`, `view is required.*`, `q is required for view=search`, `split is only valid for view=inbox`,
	`start and end must be ISO dates`,
	// The server's own log and the OpenID provider for the webmail.
	`portal: %s`, `unlock`,
	`OIDC is partially configured.*`, `PKCE with S256 is required`, `only response_type=code`, `not signed in`,
}, "|") + `)$`)

var reasonFuncs = map[string]bool{"sendRefusal": true, "replyRefusal": true, "replyCheck": true, "stepNotRun": true,
	"statusWarnings": true, "folder": true, "buildImportedRule": true}

// brandNames are the same in every language.
var brandNames = map[string]bool{
	"Gmail": true, "Google Workspace": true, "Outlook.com": true, "Microsoft 365": true, "iCloud": true,
	"Yahoo Mail": true, "AOL Mail": true, "Fastmail": true, "GMX": true, "WEB.DE": true, "Posteo": true,
	"mailbox.org": true, "Proton Mail": true, "Zoho Mail": true, "Dev mail": true, "IMAP": true,
}

// skipDirs hold no text for users (fakes, test helpers, this package).
var skipDirs = regexp.MustCompile(`(^|/)(i18n|fakehub|fakeprovider|composetest|devmail)(/|$)|plus/(ops|fakepay)\.go$|platform/doctor\.go$|automation/mmimport\.go$`)

// sourceMessages collects the messages in the Hub's source, with where they
// are. Parts that aren't literals become %s.
func sourceMessages(t *testing.T) map[string]string {
	out := map[string]string{}
	fset := token.NewFileSet()
	err := filepath.WalkDir("..", func(path string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() || !strings.HasSuffix(path, ".go") || strings.HasSuffix(path, "_test.go") ||
			skipDirs.MatchString(filepath.ToSlash(path)) {
			return err
		}
		f, err := parser.ParseFile(fset, path, nil, 0)
		if err != nil {
			return err
		}
		add := func(e ast.Expr, suffix string) {
			s, ok := literal(e)
			if ok && strings.Contains(s, " ") || ok && suffix == "" && s != "" {
				out[s+suffix] = fset.Position(e.Pos()).String()
			}
		}
		importer := strings.HasPrefix(filepath.Base(path), "ruleimport")
		ast.Inspect(f, func(n ast.Node) bool {
			switch n := n.(type) {
			case *ast.FuncDecl:
				// Functions whose result is a reason shown to the user.
				if reasonFuncs[n.Name.Name] {
					ast.Inspect(n, func(n ast.Node) bool {
						if r, ok := n.(*ast.ReturnStmt); ok {
							for _, e := range r.Results {
								add(e, "")
							}
						}
						if c, ok := n.(*ast.CallExpr); ok && identName(c.Fun) == "append" && len(c.Args) == 2 {
							add(c.Args[1], "")
						}
						return true
					})
				}
			case *ast.ValueSpec:
				for i, id := range n.Names {
					if strings.HasPrefix(id.Name, "detail") && i < len(n.Values) {
						add(n.Values[i], "")
					}
				}
			case *ast.CallExpr:
				name := ""
				switch fn := n.Fun.(type) {
				case *ast.Ident:
					name = fn.Name
				case *ast.SelectorExpr:
					name = fn.Sel.Name
				}
				if sel, isSel := n.Fun.(*ast.SelectorExpr); importer && isSel && len(n.Args) > 0 &&
					(identName(sel.X) == "errors" && name == "New" || identName(sel.X) == "fmt" && name == "Errorf") {
					// Errors of the rule importers, except positions in a script.
					if s, ok := literal(n.Args[0]); ok && !strings.HasPrefix(s, "line ") {
						add(n.Args[0], "")
					}
					return true
				}
				i, ok := messageFuncs[name]
				if name == "Errorf" { // httpx.Errorf, not fmt.Errorf
					x, isSel := n.Fun.(*ast.SelectorExpr)
					ok = isSel && identName(x.X) == "httpx"
				}
				if i < 0 {
					i = len(n.Args) - 1
				}
				if !ok || i < 0 || i >= len(n.Args) {
					return true
				}
				suffix := ""
				if name == "providerErr" {
					suffix = ": %s"
				}
				add(n.Args[i], suffix)
			case *ast.KeyValueExpr:
				if k := identName(n.Key); k == "Message" || k == "Help" || k == "Label" || k == "Detail" || k == "Reason" {
					add(n.Value, "")
				}
			case *ast.AssignStmt:
				if n.Tok == token.ADD_ASSIGN {
					return true // pieces of a longer message, listed whole in the catalog
				}
				for i, l := range n.Lhs {
					if sel, ok := l.(*ast.SelectorExpr); ok && (sel.Sel.Name == "Help" || sel.Sel.Name == "Skip" || sel.Sel.Name == "Detail") && i < len(n.Rhs) {
						add(n.Rhs[i], "")
					}
					if id := identName(l); (id == "help" || id == "msg" || id == "why" || id == "detail") && i < len(n.Rhs) {
						add(n.Rhs[i], "")
					}
				}
			}
			return true
		})
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	return out
}

func identName(e ast.Expr) string {
	if id, ok := e.(*ast.Ident); ok {
		return id.Name
	}
	return ""
}

// literal is the text of a string literal or concatenation with one; other
// operands become %s.
func literal(e ast.Expr) (string, bool) {
	switch e := e.(type) {
	case *ast.CallExpr:
		if sel, ok := e.Fun.(*ast.SelectorExpr); ok && sel.Sel.Name == "Sprintf" && len(e.Args) > 0 {
			return literal(e.Args[0])
		}
	case *ast.BasicLit:
		if e.Kind == token.STRING {
			s, err := strconv.Unquote(e.Value)
			return s, err == nil
		}
	case *ast.BinaryExpr:
		if e.Op != token.ADD {
			return "", false
		}
		a, ok := literal(e.X)
		b, ok2 := literal(e.Y)
		if !ok {
			a = "%s"
		}
		if !ok2 {
			b = "%s"
		}
		return a + b, ok || ok2
	}
	return "", false
}

var sampleArgs = strings.NewReplacer("%s", "x.example", "%d", "7", "%q", `"x.example"`, "%v", "x.example")

func TestCatalogCoversSource(t *testing.T) {
	msgs := sourceMessages(t)
	if len(msgs) < 300 {
		t.Fatalf("only %d messages found: the collector is broken", len(msgs))
	}
	var missing []string
	for msg, at := range msgs {
		if brandNames[msg] || developerOnly.MatchString(msg) {
			continue
		}
		if _, ok := catalogs[DE][msg]; ok {
			continue
		}
		if s := sampleArgs.Replace(msg); Translate(DE, s) != s {
			continue
		}
		missing = append(missing, strconv.Quote(msg)+"  "+at)
	}
	sort.Strings(missing)
	if len(missing) > 0 {
		t.Errorf("%d messages have no German translation:\n%s", len(missing), strings.Join(missing, "\n"))
	}
}
