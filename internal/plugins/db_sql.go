package plugins

import (
	"strings"
	"unicode/utf8"

	"modernc.org/sqlite"
)

func safePragma(name string, hasArg bool) bool {
	switch strings.ToLower(name) {
	case "table_info", "table_xinfo", "table_list", "index_list", "index_info", "index_xinfo", "foreign_key_list":
		return true
	case "user_version", "page_count", "page_size":
		return !hasArg
	}
	return false
}

// Enforce the policy again on SQLite's parsed operations, including statements
// expanded from views and triggers. Only Go can initiate a transaction.
func authorizePluginSQL(action sqlite.AuthorizerActionCode, a, b, _, _ string) sqlite.AuthorizerReturnCode {
	switch action {
	case sqlite.AuthAttach, sqlite.AuthDetach, sqlite.AuthCreateVTable, sqlite.AuthDropVTable,
		sqlite.AuthCreateTempTable, sqlite.AuthCreateTempView, sqlite.AuthCreateTempIndex, sqlite.AuthCreateTempTrigger:
		return sqlite.AuthorizerDeny
	case sqlite.AuthPragma:
		if !safePragma(a, b != "") {
			return sqlite.AuthorizerDeny
		}
	case sqlite.AuthFunction:
		switch strings.ToLower(b) {
		case "load_extension", "readfile", "writefile", "fts3_tokenizer":
			return sqlite.AuthorizerDeny
		}
	}
	return sqlite.AuthorizerOK
}

// Scan one statement, skipping SQL comments and quoted tokens (including
// doubled delimiters). Do not split on semicolons or count '?' inside text.
// Restrict statement starts to keep COMMIT, SAVEPOINT, VACUUM etc. out of
// caller-controlled batches. The authorizer checks quoted function names.
func validateSQL(stmt DBStatement) error {
	q := stmt.SQL
	if len(q) > maxSQLBytes || !utf8.ValidString(q) || strings.IndexByte(q, 0) >= 0 {
		return invalid("SQL must be UTF-8 text up to 512 KiB")
	}
	ended, params := false, 0
	var head [3]string
	tokens := 0
	for len(q) > 0 {
		switch {
		case strings.ContainsRune(" \t\r\n\f", rune(q[0])):
			q = q[1:]
			continue
		case strings.HasPrefix(q, "--"):
			_, q, _ = strings.Cut(q, "\n")
			continue
		case strings.HasPrefix(q, "/*"):
			_, rest, ok := strings.Cut(q[2:], "*/")
			if !ok {
				return invalid("unterminated SQL comment")
			}
			q = rest
			continue
		}
		if ended {
			return invalid("only one SQL statement is allowed")
		}
		token := q[:1]
		q = q[1:]
		switch token {
		case ";":
			ended = true
			continue
		case "'", "\"", "`", "[":
			close := token
			if token == "[" {
				close = "]"
			}
			for {
				_, rest, ok := strings.Cut(q, close)
				if !ok {
					return invalid("unterminated SQL quote")
				}
				q = rest
				if close == "]" || !strings.HasPrefix(q, close) {
					break
				}
				q = q[1:]
			}
		case "?":
			if len(q) > 0 && q[0] >= '0' && q[0] <= '9' {
				return invalid("use plain ? parameters")
			}
			params++
		case ":", "$", "@":
			return invalid("use positional ? parameters")
		default:
			if sqlWordByte(token[0]) {
				n := 0
				for n < len(q) && sqlWordByte(q[n]) {
					n++
				}
				token = strings.ToLower(token + q[:n])
				q = q[n:]
				switch token {
				case "attach", "detach", "load_extension", "vacuum":
					return invalid("SQL operation %q is not allowed", token)
				}
			}
		}
		if tokens < len(head) {
			head[tokens] = token
		}
		tokens++
	}
	switch head[0] {
	case "select", "values", "with", "insert", "update", "replace", "delete", "create", "alter", "drop", "reindex", "analyze", "explain":
	case "pragma":
		if !safePragma(head[1], tokens > 2) || (tokens > 2 && head[2] != "(") {
			return invalid("only read-only schema and size pragmas are allowed")
		}
	default:
		return invalid("unsupported SQL statement")
	}
	if params != len(stmt.Params) {
		return invalid("expected %d positional SQL parameters", params)
	}
	return nil
}

func sqlWordByte(b byte) bool {
	return b >= 'a' && b <= 'z' || b >= 'A' && b <= 'Z' || b >= '0' && b <= '9' || b == '_' || b >= 128
}
