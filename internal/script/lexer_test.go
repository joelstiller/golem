package script

import (
	"testing"
)

func TestLex_SimpleWord(t *testing.T) {
	stmts := Lex("kill wolf")
	if len(stmts) != 1 {
		t.Fatalf("expected 1 statement, got %d", len(stmts))
	}
	if len(stmts[0]) != 2 {
		t.Fatalf("expected 2 tokens, got %d", len(stmts[0]))
	}
	if stmts[0][0].Value != "kill" || stmts[0][1].Value != "wolf" {
		t.Errorf("unexpected tokens: %v", stmts[0])
	}
}

func TestLex_Block(t *testing.T) {
	stmts := Lex("alias heal { get blue; quaff blue }")
	if len(stmts) != 1 {
		t.Fatalf("expected 1 statement, got %d", len(stmts))
	}
	toks := stmts[0]
	if toks[0].Value != "alias" || toks[0].Kind != TokWord {
		t.Errorf("expected word 'alias', got %v", toks[0])
	}
	if toks[1].Value != "heal" {
		t.Errorf("expected 'heal', got %v", toks[1])
	}
	if toks[2].Kind != TokBlock || toks[2].Value != "get blue; quaff blue" {
		t.Errorf("expected block, got %v", toks[2])
	}
}

func TestLex_SemicolonSeparation(t *testing.T) {
	stmts := Lex("n;s;e")
	if len(stmts) != 3 {
		t.Fatalf("expected 3 statements, got %d", len(stmts))
	}
	words := []string{"n", "s", "e"}
	for i, w := range words {
		if stmts[i][0].Value != w {
			t.Errorf("stmt %d: expected %q, got %q", i, w, stmts[i][0].Value)
		}
	}
}

func TestLex_Comment(t *testing.T) {
	stmts := Lex("// this is a comment\nkill wolf")
	if len(stmts) != 1 {
		t.Fatalf("expected 1 statement (comment stripped), got %d", len(stmts))
	}
	if stmts[0][0].Value != "kill" {
		t.Errorf("expected 'kill', got %q", stmts[0][0].Value)
	}
}

func TestLex_AtPrefixStripped(t *testing.T) {
	stmts := Lex("@alias heal { quaff blue }")
	if len(stmts) != 1 {
		t.Fatalf("expected 1 statement, got %d", len(stmts))
	}
	if stmts[0][0].Value != "alias" {
		t.Errorf("expected 'alias' after @ strip, got %q", stmts[0][0].Value)
	}
}

func TestLex_NestedBlock(t *testing.T) {
	stmts := Lex("if $x == 1 { if $y == 2 { echo hi } }")
	if len(stmts) != 1 {
		t.Fatalf("expected 1 statement, got %d", len(stmts))
	}
	// Last token should be a block containing the nested if
	last := stmts[0][len(stmts[0])-1]
	if last.Kind != TokBlock {
		t.Errorf("expected block, got %v", last)
	}
	if last.Value != "if $y == 2 { echo hi }" {
		t.Errorf("unexpected block content: %q", last.Value)
	}
}

func TestLex_MultiLineBlock(t *testing.T) {
	src := "alias buffme {\n    onslaught\n    triage\n}"
	stmts := Lex(src)
	if len(stmts) != 1 {
		t.Fatalf("expected 1 statement, got %d", len(stmts))
	}
	block := stmts[0][2]
	if block.Kind != TokBlock {
		t.Errorf("expected block token")
	}
	// block interior should contain both commands
	if block.Value == "" {
		t.Error("block should not be empty")
	}
}

func TestLex_EmptyInput(t *testing.T) {
	stmts := Lex("")
	if len(stmts) != 0 {
		t.Errorf("expected 0 statements for empty input, got %d", len(stmts))
	}
}

func TestLex_OnlyComment(t *testing.T) {
	stmts := Lex("// nothing here")
	if len(stmts) != 0 {
		t.Errorf("expected 0 statements, got %d", len(stmts))
	}
}

func TestLex_ElseOnSameLine(t *testing.T) {
	src := "if $x == 1 { echo yes } else { echo no }"
	stmts := Lex(src)
	if len(stmts) != 1 {
		t.Fatalf("expected 1 statement (if+else on one line), got %d", len(stmts))
	}
	// tokens: if $x == 1 {block} else {block}
	toks := stmts[0]
	if toks[0].Value != "if" {
		t.Errorf("expected 'if', got %q", toks[0].Value)
	}
	// find else token
	foundElse := false
	for _, tok := range toks {
		if tok.Kind == TokWord && tok.Value == "else" {
			foundElse = true
		}
	}
	if !foundElse {
		t.Error("expected 'else' token in same statement")
	}
}
