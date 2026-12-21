// Package expression parses and evaluates the boolean expressions shared by
// --limit and --tags. Each caller supplies a resolver that defines what names
// mean and which entries a NOT expression can select.
package expression

import "fmt"

// Node is one AST node: an Ident leaf, or a Not/And/Or combinator over its
// operands.
type Node interface {
	isNode()
}

// Ident is a leaf referring to a single name - a host, group, or tag,
// depending on the resolver it is later evaluated against.
type Ident struct {
	Name string
}

// Not is the unary complement of X against the resolver's universe.
type Not struct {
	X Node
}

// And is the intersection of X and Y.
type And struct {
	X, Y Node
}

// Or is the union of X and Y.
type Or struct {
	X, Y Node
}

func (*Ident) isNode() {}
func (*Not) isNode()   {}
func (*And) isNode()   {}
func (*Or) isNode()    {}

type parser struct {
	expr string
	toks []token
	pos  int
}

// Parse parses expr into an AST ready for Eval. Grammar, tightest to
// loosest:
//
//	primary := IDENT | '(' expr ')'
//	unary   := NOT unary | primary
//	and     := unary (AND unary)*
//	or      := and (OR and)*
//	expr    := or
func Parse(expr string) (Node, error) {
	p := &parser{expr: expr, toks: lex(expr)}
	if p.peek().kind == tokEOF {
		return nil, &SyntaxError{Expr: expr, Pos: 0, Msg: "empty expression"}
	}
	node, err := p.parseOr()
	if err != nil {
		return nil, err
	}
	if tok := p.peek(); tok.kind != tokEOF {
		return nil, &SyntaxError{Expr: expr, Pos: tok.pos, Msg: fmt.Sprintf("unexpected %q", tok.text)}
	}
	return node, nil
}

func (p *parser) peek() token {
	return p.toks[p.pos]
}

func (p *parser) advance() token {
	tok := p.toks[p.pos]
	if p.pos < len(p.toks)-1 {
		p.pos++
	}
	return tok
}

func (p *parser) parseOr() (Node, error) {
	left, err := p.parseAnd()
	if err != nil {
		return nil, err
	}
	for p.peek().kind == tokOr {
		p.advance()
		right, err := p.parseAnd()
		if err != nil {
			return nil, err
		}
		left = &Or{X: left, Y: right}
	}
	return left, nil
}

func (p *parser) parseAnd() (Node, error) {
	left, err := p.parseUnary()
	if err != nil {
		return nil, err
	}
	for p.peek().kind == tokAnd {
		p.advance()
		right, err := p.parseUnary()
		if err != nil {
			return nil, err
		}
		left = &And{X: left, Y: right}
	}
	return left, nil
}

func (p *parser) parseUnary() (Node, error) {
	if p.peek().kind == tokNot {
		p.advance()
		x, err := p.parseUnary()
		if err != nil {
			return nil, err
		}
		return &Not{X: x}, nil
	}
	return p.parsePrimary()
}

func (p *parser) parsePrimary() (Node, error) {
	tok := p.peek()
	switch tok.kind {
	case tokIdent:
		p.advance()
		return &Ident{Name: tok.text}, nil
	case tokLParen:
		p.advance()
		node, err := p.parseOr()
		if err != nil {
			return nil, err
		}
		if p.peek().kind != tokRParen {
			return nil, &SyntaxError{Expr: p.expr, Pos: p.peek().pos, Msg: "expected ')'"}
		}
		p.advance()
		return node, nil
	case tokEOF:
		return nil, &SyntaxError{Expr: p.expr, Pos: tok.pos, Msg: "expected a name, 'NOT', or '('"}
	default:
		return nil, &SyntaxError{Expr: p.expr, Pos: tok.pos, Msg: fmt.Sprintf("unexpected %q", tok.text)}
	}
}
