package github

import (
	"errors"
	"slices"
	"strings"
)

var errGraphQL = errors.New("orchestrator cannot read this GraphQL document, so it does not send it")

// mutationsOf are the root fields of the mutations in a GraphQL document, by their real names and not their aliases. A
// document with only queries has none. Whatever the reader does not know, such as a fragment at the root of a mutation,
// is an error: it could hide a field.
func mutationsOf(doc string) ([]string, error) {
	tokens, err := lex(doc)
	if err != nil {
		return nil, err
	}
	p := &parser{tokens: tokens}
	var fields []string
	for !p.done() {
		switch word := p.next(); word {
		case "{":
			p.at--
			p.skipGroup()
		case "query", "mutation":
			if name(p.peek()) {
				p.next()
			}
			if p.peek() == "(" {
				p.skipGroup()
			}
			p.skipDirectives()
			if word == "mutation" {
				fields = append(fields, p.rootFields()...)
			} else {
				p.skipGroup()
			}
		case "fragment":
			if !name(p.next()) || p.next() != "on" || !name(p.next()) {
				return nil, errGraphQL
			}
			p.skipDirectives()
			p.skipGroup()
		default:
			return nil, errGraphQL
		}
		if p.bad {
			return nil, errGraphQL
		}
	}
	return fields, nil
}

// onlyReads says whether a GraphQL document has no mutation.
func onlyReads(doc string) bool {
	mutations, err := mutationsOf(doc)
	return err == nil && len(mutations) == 0
}

type parser struct {
	tokens []string
	at     int
	bad    bool
}

func (p *parser) done() bool { return p.bad || p.at >= len(p.tokens) }

func (p *parser) peek() string {
	if p.at >= len(p.tokens) {
		return ""
	}
	return p.tokens[p.at]
}

func (p *parser) next() string {
	t := p.peek()
	if t == "" {
		p.bad = true
	}
	p.at++
	return t
}

var closing = map[string]string{"(": ")", "[": "]", "{": "}"}

// skipGroup passes a bracket and all it holds.
func (p *parser) skipGroup() {
	var open []string
	for !p.bad {
		t := p.next()
		switch {
		case closing[t] != "":
			open = append(open, closing[t])
		case len(open) == 0:
			p.bad = true
		case t == ")" || t == "]" || t == "}":
			if open[len(open)-1] != t {
				p.bad = true
			}
			open = open[:len(open)-1]
		}
		if len(open) == 0 {
			return
		}
	}
}

func (p *parser) skipDirectives() {
	for p.peek() == "@" {
		p.next()
		if !name(p.next()) {
			p.bad = true
		}
		if p.peek() == "(" {
			p.skipGroup()
		}
	}
}

func (p *parser) rootFields() []string {
	if p.next() != "{" {
		p.bad = true
	}
	var fields []string
	for !p.bad && p.peek() != "}" {
		field := p.next()
		if p.peek() == ":" {
			p.next()
			field = p.next()
		}
		if !name(field) {
			p.bad = true
		}
		fields = append(fields, field)
		if p.peek() == "(" {
			p.skipGroup()
		}
		p.skipDirectives()
		if p.peek() == "{" {
			p.skipGroup()
		}
	}
	p.next()
	return fields
}

func nameByte(b byte, first bool) bool {
	return b == '_' || b >= 'a' && b <= 'z' || b >= 'A' && b <= 'Z' || !first && b >= '0' && b <= '9'
}

func name(token string) bool { return token != "" && nameByte(token[0], true) }

// lex splits a GraphQL document into names, numbers and punctuation. A string becomes the token `"`, since only what
// is outside of strings and comments names a field.
func lex(doc string) ([]string, error) {
	var tokens []string
	for i := 0; i < len(doc); {
		b := doc[i]
		switch {
		case strings.IndexByte(" \t\r\n,", b) >= 0:
			i++
		case b == '#':
			end := strings.IndexAny(doc[i:], "\r\n")
			if end < 0 {
				return tokens, nil
			}
			i += end
		case strings.HasPrefix(doc[i:], `"""`):
			end := i + 3
			for ; end < len(doc) && !strings.HasPrefix(doc[end:], `"""`); end++ {
				if strings.HasPrefix(doc[end:], `\"""`) {
					end += 3
				}
			}
			if end >= len(doc) {
				return nil, errGraphQL
			}
			tokens, i = append(tokens, `"`), end+3
		case b == '"':
			end := i + 1
			for ; end < len(doc) && doc[end] != '"'; end++ {
				if doc[end] == '\n' || doc[end] == '\r' {
					return nil, errGraphQL
				}
				if strings.HasPrefix(doc[end:], `\"`) || strings.HasPrefix(doc[end:], `\\`) {
					end++
				}
			}
			if end >= len(doc) {
				return nil, errGraphQL
			}
			tokens, i = append(tokens, `"`), end+1
		case strings.HasPrefix(doc[i:], "..."):
			tokens, i = append(tokens, "..."), i+3
		case strings.IndexByte("!$&():=@[]{|}", b) >= 0:
			tokens, i = append(tokens, string(b)), i+1
		case nameByte(b, true):
			end := i + 1
			for end < len(doc) && nameByte(doc[end], false) {
				end++
			}
			tokens, i = append(tokens, doc[i:end]), end
		case b == '-' || b >= '0' && b <= '9':
			end := i + 1
			for end < len(doc) && (nameByte(doc[end], false) || slices.Contains([]byte("+-."), doc[end])) {
				end++
			}
			tokens, i = append(tokens, doc[i:end]), end
		default:
			return nil, errGraphQL
		}
	}
	return tokens, nil
}
