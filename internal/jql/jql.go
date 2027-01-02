// Package jql 解析 Jira 查詢語言的支援子集。不認得的語法一律回報錯誤，不忽略。
package jql

import (
	"strings"
	"unicode"
)

// Error 指出查詢中不支援或錯誤的部分。
type Error struct {
	Code   string // jql_syntax、jql_unsupported、jql_unknown_field、jql_unknown_value
	Detail string
}

func (e *Error) Error() string { return e.Code + ": " + e.Detail }

// Expr 是 And、Or、Not 或 Clause。
type Expr interface{}

type And []Expr
type Or []Expr
type Not struct{ X Expr }

// Op 是比較運算子。
type Op string

const (
	Eq       Op = "="
	Ne       Op = "!="
	Gt       Op = ">"
	Ge       Op = ">="
	Lt       Op = "<"
	Le       Op = "<="
	Contains Op = "~"
	Excludes Op = "!~"
	In       Op = "in"
	NotIn    Op = "not in"
	IsEmpty  Op = "is empty"
	NotEmpty Op = "is not empty"
)

type Value struct {
	Text   string
	Quoted bool
	// Func 非空代表函式呼叫，Args 為其參數。
	Func string
	Args []string
}

type Clause struct {
	Field  string
	Op     Op
	Values []Value
}

type Order struct {
	Field string
	Desc  bool
}

type Query struct {
	Where Expr // nil 表示全部
	Order []Order
}

type token struct {
	text   string
	quoted bool
	symbol bool
}

func lex(s string) ([]token, error) {
	var out []token
	r := []rune(s)
	for i := 0; i < len(r); {
		c := r[i]
		switch {
		case unicode.IsSpace(c):
			i++
		case c == '"' || c == '\'':
			var b strings.Builder
			j := i + 1
			for ; j < len(r) && r[j] != c; j++ {
				if r[j] == '\\' && j+1 < len(r) {
					j++
					// 保留跳脫的引號供片語搜尋使用
					if r[j] != c && r[j] != '\\' {
						b.WriteRune('\\')
					}
				}
				b.WriteRune(r[j])
			}
			if j >= len(r) {
				return nil, &Error{"jql_syntax", "引號未結束"}
			}
			out = append(out, token{text: b.String(), quoted: true})
			i = j + 1
		case c == '(' || c == ')' || c == ',' || c == '=' || c == '~':
			out = append(out, token{text: string(c), symbol: true})
			i++
		case c == '!' || c == '>' || c == '<':
			if i+1 < len(r) && (r[i+1] == '=' || (c == '!' && r[i+1] == '~')) {
				out = append(out, token{text: string(r[i : i+2]), symbol: true})
				i += 2
			} else if c == '!' {
				return nil, &Error{"jql_syntax", "!"}
			} else {
				out = append(out, token{text: string(c), symbol: true})
				i++
			}
		default:
			j := i
			for j < len(r) && !unicode.IsSpace(r[j]) && !strings.ContainsRune(`()=~!<>,"'`, r[j]) {
				j++
			}
			out = append(out, token{text: string(r[i:j])})
			i = j
		}
	}
	return out, nil
}

type parser struct {
	tokens []token
	pos    int
	depth  int
}

// word 回傳目前的未加引號單字（小寫）。
func (p *parser) word() string {
	if p.pos < len(p.tokens) && !p.tokens[p.pos].quoted && !p.tokens[p.pos].symbol {
		return strings.ToLower(p.tokens[p.pos].text)
	}
	return ""
}

func (p *parser) symbol(s string) bool {
	if p.pos < len(p.tokens) && p.tokens[p.pos].symbol && p.tokens[p.pos].text == s {
		p.pos++
		return true
	}
	return false
}

func (p *parser) keyword(s string) bool {
	if p.word() == s {
		p.pos++
		return true
	}
	return false
}

func (p *parser) here() string {
	if p.pos < len(p.tokens) {
		return p.tokens[p.pos].text
	}
	return "（查詢結尾）"
}

// Parse 解析查詢字串。
func Parse(s string) (Query, error) {
	var q Query
	if len(s) > 10000 {
		return q, &Error{"jql_syntax", "查詢過長"}
	}
	tokens, err := lex(s)
	if err != nil {
		return q, err
	}
	p := &parser{tokens: tokens}
	if len(tokens) > 0 && p.word() != "order" {
		if q.Where, err = p.or(); err != nil {
			return q, err
		}
	}
	if p.keyword("order") {
		if !p.keyword("by") {
			return q, &Error{"jql_syntax", p.here()}
		}
		for {
			if p.pos >= len(p.tokens) || p.tokens[p.pos].symbol {
				return q, &Error{"jql_syntax", p.here()}
			}
			o := Order{Field: p.tokens[p.pos].text}
			p.pos++
			if p.keyword("desc") {
				o.Desc = true
			} else {
				p.keyword("asc")
			}
			q.Order = append(q.Order, o)
			if !p.symbol(",") {
				break
			}
		}
	}
	if p.pos < len(p.tokens) {
		return q, &Error{"jql_syntax", p.here()}
	}
	return q, nil
}

func (p *parser) or() (Expr, error) {
	var list Or
	for {
		x, err := p.and()
		if err != nil {
			return nil, err
		}
		list = append(list, x)
		if !p.keyword("or") {
			break
		}
	}
	if len(list) == 1 {
		return list[0], nil
	}
	return list, nil
}

func (p *parser) and() (Expr, error) {
	var list And
	for {
		x, err := p.unary()
		if err != nil {
			return nil, err
		}
		list = append(list, x)
		if !p.keyword("and") {
			break
		}
	}
	if len(list) == 1 {
		return list[0], nil
	}
	return list, nil
}

func (p *parser) unary() (Expr, error) {
	p.depth++
	defer func() { p.depth-- }()
	if p.depth > 50 {
		return nil, &Error{"jql_syntax", "括號巢狀過深"}
	}
	if p.keyword("not") {
		x, err := p.unary()
		if err != nil {
			return nil, err
		}
		return Not{x}, nil
	}
	if p.symbol("(") {
		x, err := p.or()
		if err != nil {
			return nil, err
		}
		if !p.symbol(")") {
			return nil, &Error{"jql_syntax", "缺少 )"}
		}
		return x, nil
	}
	return p.clause()
}

func (p *parser) clause() (Expr, error) {
	if p.pos >= len(p.tokens) || p.tokens[p.pos].symbol {
		return nil, &Error{"jql_syntax", p.here()}
	}
	c := Clause{Field: p.tokens[p.pos].text}
	p.pos++
	switch {
	case p.keyword("in"):
		c.Op = In
	case p.keyword("not"):
		if !p.keyword("in") {
			return nil, &Error{"jql_syntax", p.here()}
		}
		c.Op = NotIn
	case p.keyword("is"):
		c.Op = IsEmpty
		if p.keyword("not") {
			c.Op = NotEmpty
		}
		if !p.keyword("empty") && !p.keyword("null") {
			return nil, &Error{"jql_unsupported", "is " + p.here()}
		}
		return c, nil
	case p.word() == "was" || p.word() == "changed":
		return nil, &Error{"jql_unsupported", p.here()}
	default:
		if p.pos >= len(p.tokens) || !p.tokens[p.pos].symbol {
			return nil, &Error{"jql_syntax", p.here()}
		}
		switch op := Op(p.tokens[p.pos].text); op {
		case Eq, Ne, Gt, Ge, Lt, Le, Contains, Excludes:
			c.Op = op
			p.pos++
		default:
			return nil, &Error{"jql_syntax", p.here()}
		}
	}
	if c.Op == In || c.Op == NotIn {
		if !p.symbol("(") {
			// 允許 in membersOf("x") 這類直接接函式
			v, err := p.value()
			if err != nil {
				return nil, err
			}
			if v.Func == "" {
				return nil, &Error{"jql_syntax", "in 之後需要 ("}
			}
			c.Values = []Value{v}
			return c, nil
		}
		for {
			v, err := p.value()
			if err != nil {
				return nil, err
			}
			c.Values = append(c.Values, v)
			if !p.symbol(",") {
				break
			}
		}
		if !p.symbol(")") {
			return nil, &Error{"jql_syntax", "缺少 )"}
		}
		return c, nil
	}
	v, err := p.value()
	if err != nil {
		return nil, err
	}
	// = EMPTY 與 != EMPTY 視同 IS EMPTY
	if !v.Quoted && v.Func == "" && (strings.EqualFold(v.Text, "empty") || strings.EqualFold(v.Text, "null")) {
		switch c.Op {
		case Eq:
			c.Op = IsEmpty
			return c, nil
		case Ne:
			c.Op = NotEmpty
			return c, nil
		}
	}
	c.Values = []Value{v}
	return c, nil
}

func (p *parser) value() (Value, error) {
	if p.pos >= len(p.tokens) || p.tokens[p.pos].symbol {
		return Value{}, &Error{"jql_syntax", p.here()}
	}
	t := p.tokens[p.pos]
	p.pos++
	if !t.quoted && p.symbol("(") {
		v := Value{Func: t.text}
		for !p.symbol(")") {
			if p.pos >= len(p.tokens) || p.tokens[p.pos].symbol {
				return v, &Error{"jql_syntax", "缺少 )"}
			}
			v.Args = append(v.Args, p.tokens[p.pos].text)
			p.pos++
			p.symbol(",")
		}
		return v, nil
	}
	return Value{Text: t.text, Quoted: t.quoted}, nil
}
