package formula

import (
	"strings"

	"spreadsheetaudit/internal/model"
)

type parser struct {
	tokens []token
	pos    int
	sheet  string
}

// Parse parses a formula with an optional leading "=". Bare cell references
// are resolved against defaultSheet.
func Parse(input, defaultSheet string) (Expr, error) {
	raw := strings.TrimSpace(input)
	if strings.HasPrefix(raw, "=") {
		raw = strings.TrimSpace(raw[1:])
	}
	if raw == "" {
		return nil, parseError("empty expression")
	}
	tokens, err := lex(raw)
	if err != nil {
		return nil, err
	}
	p := &parser{tokens: tokens, sheet: defaultSheet}
	expr, err := p.parseComparison()
	if err != nil {
		return nil, err
	}
	if tok := p.peek(); tok.kind != tokEOF {
		return nil, parseError("unexpected token %q at %d", tok.text, tok.pos)
	}
	return expr, nil
}

func (p *parser) peek() token { return p.tokens[p.pos] }

func (p *parser) next() token {
	t := p.tokens[p.pos]
	if t.kind != tokEOF {
		p.pos++
	}
	return t
}

func (p *parser) acceptOp(op string) bool {
	if p.peek().kind == tokOp && p.peek().text == op {
		p.next()
		return true
	}
	return false
}

func (p *parser) parseComparison() (Expr, error) {
	left, err := p.parseAdditive()
	if err != nil {
		return nil, err
	}
	for p.peek().kind == tokOp {
		op := p.peek().text
		if !isComparison(op) {
			break
		}
		p.next()
		right, err := p.parseAdditive()
		if err != nil {
			return nil, err
		}
		left = &binaryExpr{op: normalizeOp(op), left: left, right: right}
	}
	return left, nil
}

func normalizeOp(op string) string {
	if op == "!=" {
		return "<>"
	}
	return op
}

func (p *parser) parseAdditive() (Expr, error) {
	left, err := p.parseMultiplicative()
	if err != nil {
		return nil, err
	}
	for p.peek().kind == tokOp && (p.peek().text == "+" || p.peek().text == "-" || p.peek().text == "&") {
		op := p.next().text
		right, err := p.parseMultiplicative()
		if err != nil {
			return nil, err
		}
		left = &binaryExpr{op: op, left: left, right: right}
	}
	return left, nil
}

func (p *parser) parseMultiplicative() (Expr, error) {
	left, err := p.parseUnary()
	if err != nil {
		return nil, err
	}
	for p.peek().kind == tokOp && (p.peek().text == "*" || p.peek().text == "/") {
		op := p.next().text
		right, err := p.parseUnary()
		if err != nil {
			return nil, err
		}
		left = &binaryExpr{op: op, left: left, right: right}
	}
	return left, nil
}

func (p *parser) parseUnary() (Expr, error) {
	if p.peek().kind == tokOp && (p.peek().text == "+" || p.peek().text == "-") {
		op := p.next().text
		x, err := p.parseUnary()
		if err != nil {
			return nil, err
		}
		return &unaryExpr{op: op, x: x}, nil
	}
	return p.parsePower()
}

func (p *parser) parsePower() (Expr, error) {
	left, err := p.parsePostfix()
	if err != nil {
		return nil, err
	}
	if p.acceptOp("^") {
		right, err := p.parseUnary()
		if err != nil {
			return nil, err
		}
		return &binaryExpr{op: "^", left: left, right: right}, nil
	}
	return left, nil
}

func (p *parser) parsePostfix() (Expr, error) {
	x, err := p.parsePrimary()
	if err != nil {
		return nil, err
	}
	for p.acceptOp("%") {
		x = &unaryExpr{op: "%", x: x}
	}
	return x, nil
}

func (p *parser) parsePrimary() (Expr, error) {
	tok := p.peek()
	switch tok.kind {
	case tokNumber:
		p.next()
		return &numberExpr{n: tok.num}, nil
	case tokString:
		p.next()
		return &stringExpr{s: tok.text}, nil
	case tokIdent:
		return p.parseIdent()
	case tokOp:
		if tok.text == "(" {
			p.next()
			expr, err := p.parseComparison()
			if err != nil {
				return nil, err
			}
			if !p.acceptOp(")") {
				return nil, parseError("expected ')' at %d", p.peek().pos)
			}
			return expr, nil
		}
	}
	return nil, parseError("expected expression at %d", tok.pos)
}

func (p *parser) parseIdent() (Expr, error) {
	tok := p.next()
	upper := strings.ToUpper(tok.text)
	if upper == "TRUE" || upper == "FALSE" {
		return &boolExpr{b: upper == "TRUE"}, nil
	}
	if p.peek().kind == tokOp && p.peek().text == "(" {
		p.next()
		var args []Expr
		if !p.acceptOp(")") {
			for {
				arg, err := p.parseComparison()
				if err != nil {
					return nil, err
				}
				args = append(args, arg)
				if p.acceptOp(")") {
					break
				}
				if !p.acceptOp(",") {
					return nil, parseError("expected ',' or ')' at %d", p.peek().pos)
				}
			}
		}
		return &funcExpr{name: upper, args: args}, nil
	}

	first := token{kind: tokIdent, text: tok.text, pos: tok.pos}
	left, err := p.parseCell(first)
	if err != nil {
		return nil, err
	}
	if !p.acceptOp(":") {
		return &refExpr{ref: left}, nil
	}
	rightTok := p.peek()
	if rightTok.kind != tokIdent {
		return nil, parseError("expected range end at %d", rightTok.pos)
	}
	p.next()
	right, err := p.parseCellWithSheet(rightTok, left.Sheet)
	if err != nil {
		return nil, parseError("invalid range end %q", rightTok.text)
	}
	return &rangeExpr{rng: model.Range{
		Sheet: left.Sheet, Start: left, End: right,
	}.Normalized()}, nil
}

func (p *parser) parseCell(first token) (model.Ref, error) {
	return p.parseCellWithSheet(first, p.sheet)
}

func (p *parser) parseCellWithSheet(first token, defaultSheet string) (model.Ref, error) {
	sheet := p.sheet
	addr := first.text
	if p.peek().kind == tokOp && p.peek().text == "!" {
		p.next()
		sheet = first.text
		addrTok := p.peek()
		if addrTok.kind != tokIdent {
			return model.Ref{}, parseError("expected cell address after '!'")
		}
		p.next()
		addr = addrTok.text
	} else {
		sheet = defaultSheet
	}
	ref, err := model.ParseRef(addr, sheet)
	if err != nil {
		return model.Ref{}, parseError("%v", err)
	}
	return ref, nil
}
