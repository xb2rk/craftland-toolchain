package generation

import (
	"regexp"
	"strings"
)

// Declaration is one parsed library function declaration. Signature
// candidates retain declaration ownership and overloads: IDs alias
// across APIs, so neither the numeric ID nor the name alone is unique.
type Declaration struct {
	Owner, Name string
	Params      []string
	Return      string
}

var funcDeclaration = regexp.MustCompile(`^func[ \t]+([A-Za-z_]\w*)[ \t]*\(([^()]*)\)[ \t]*([^{};]*)$`)

// Read plain library declarations conservatively. A nested generic comma
// is not a parameter separator. Do not infer IDs from declaration order.
// Read plain library declarations conservatively. A nested generic comma
// is not a parameter separator. Do not infer IDs from declaration order.
func Declarations(owner string, data []byte) map[string][]Declaration {
	out := map[string][]Declaration{}
	text := StripComments(string(data))
	for _, line := range strings.Split(text, "\n") {
		m := funcDeclaration.FindStringSubmatch(strings.TrimSpace(line))
		if m == nil {
			continue
		}
		d := Declaration{Owner: owner, Name: m[1], Return: strings.Join(strings.Fields(m[3]), "")}
		args := strings.TrimSpace(m[2])
		depth, start := 0, 0
		valid := true
		if args != "" {
			for i, c := range args + "," {
				switch c {
				case '<':
					depth++
				case '>':
					depth--
				case ',':
					if depth != 0 {
						continue
					}
					fields := strings.Fields(args[start:i])
					if len(fields) < 2 {
						valid = false
						break
					}
					d.Params = append(d.Params, strings.Join(fields[1:], ""))
					start = i + 1
				}
				if depth < 0 {
					valid = false
				}
			}
		}
		if valid && depth == 0 {
			out[d.Name] = append(out[d.Name], d)
		}
	}
	return out
}

// StripComments removes // and /* */ comments while preserving string
// literals and newline positions (block comments become spaces except
// newlines, line comments become a single space).
func StripComments(text string) string {
	var b strings.Builder
	b.Grow(len(text))
	i := 0
	n := len(text)
	for i < n {
		c := text[i]
		if c == '"' {
			j := SkipStringAt(text, i)
			b.WriteString(text[i:j])
			i = j
			continue
		}
		if c == '/' && i+1 < n && text[i+1] == '/' {
			j := strings.IndexByte(text[i:], 10)
			end := n
			if j >= 0 {
				end = i + j
			}
			b.WriteByte(' ')
			i = end
			continue
		}
		if c == '/' && i+1 < n && text[i+1] == '*' {
			rel := strings.Index(text[i+2:], "*/")
			end := n
			if rel >= 0 {
				end = i + 2 + rel + 2
			}
			for k := i; k < end; k++ {
				if text[k] == 10 {
					b.WriteByte(10)
				} else {
					b.WriteByte(' ')
				}
			}
			i = end
			continue
		}
		b.WriteByte(c)
		i++
	}
	return b.String()
}

// SkipStringAt returns the index just past the closing quote of the
// string literal starting at i (text[i] is assumed to be '"'), skipping
// the byte after each backslash escape; it returns len(text) if the
// literal is unterminated.
func SkipStringAt(text string, i int) int {
	j := i + 1
	n := len(text)
	for j < n {
		if text[j] == 92 {
			j += 2
			continue
		}
		if text[j] == '"' {
			return j + 1
		}
		j++
	}
	return n
}
