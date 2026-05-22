package script

import "strings"

// TokenKind identifies the type of a script token.
type TokenKind int

const (
	TokWord  TokenKind = iota // bare word or identifier
	TokBlock                  // { content } — Value holds interior without braces
)

// Token is a single lexical unit.
type Token struct {
	Kind  TokenKind
	Value string
}

// Lex breaks src into a list of statements, each a []Token.
// Statements are separated by newlines or ';' at brace-depth 0.
// '//' comments consume to end of line.
// A leading '@' on the first word of a statement is stripped (interactive prefix).
// Blocks { } are returned as a single TokBlock token (depth-aware, may span lines).
func Lex(src string) [][]Token {
	l := &lexer{src: []rune(src)}
	return l.run()
}

type lexer struct {
	src []rune
	pos int
}

func (l *lexer) run() [][]Token {
	var stmts [][]Token
	var cur []Token

	flush := func() {
		if len(cur) == 0 {
			return
		}
		// strip leading @ from first word (interactive mode prefix)
		if cur[0].Kind == TokWord && strings.HasPrefix(cur[0].Value, "@") {
			cur[0].Value = cur[0].Value[1:]
			if cur[0].Value == "" {
				cur = cur[1:]
			}
		}
		if len(cur) > 0 {
			stmts = append(stmts, cur)
		}
		cur = nil
	}

	for l.pos < len(l.src) {
		r := l.src[l.pos]

		if r == ' ' || r == '\t' {
			l.pos++
			continue
		}

		if r == '\n' || r == '\r' || r == ';' {
			l.pos++
			flush()
			continue
		}

		// comment — consume to end of line
		if r == '/' && l.pos+1 < len(l.src) && l.src[l.pos+1] == '/' {
			for l.pos < len(l.src) && l.src[l.pos] != '\n' {
				l.pos++
			}
			flush()
			continue
		}

		if r == '{' {
			cur = append(cur, l.readBlock())
			continue
		}

		cur = append(cur, l.readWord())
	}
	flush()
	return stmts
}

func (l *lexer) readBlock() Token {
	l.pos++ // skip opening '{'
	depth := 1
	start := l.pos
	for l.pos < len(l.src) {
		switch l.src[l.pos] {
		case '{':
			depth++
		case '}':
			depth--
			if depth == 0 {
				inner := strings.TrimSpace(string(l.src[start:l.pos]))
				l.pos++ // skip closing '}'
				return Token{Kind: TokBlock, Value: inner}
			}
		}
		l.pos++
	}
	// unclosed block — return what we have
	return Token{Kind: TokBlock, Value: strings.TrimSpace(string(l.src[start:l.pos]))}
}

func (l *lexer) readWord() Token {
	start := l.pos
	for l.pos < len(l.src) {
		r := l.src[l.pos]
		if r == ' ' || r == '\t' || r == '\n' || r == '\r' || r == '{' || r == ';' {
			break
		}
		l.pos++
	}
	return Token{Kind: TokWord, Value: string(l.src[start:l.pos])}
}
