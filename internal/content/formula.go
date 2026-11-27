package content

import (
	"errors"
	"strings"
	"unicode"
)

var mathSymbols = strings.NewReplacer(
	"α", `\alpha `, "β", `\beta `, "γ", `\gamma `, "δ", `\delta `, "ε", `\epsilon `,
	"θ", `\theta `, "λ", `\lambda `, "μ", `\mu `, "π", `\pi `, "ρ", `\rho `,
	"σ", `\sigma `, "φ", `\phi `, "ω", `\omega `, "Δ", `\Delta `, "Ω", `\Omega `,
	"−", "-", "×", `\times `, "·", `\cdot `, "÷", `\div `, "±", `\pm `, "∓", `\mp `,
	"≠", `\ne `, "≈", `\approx `, "≤", `\le `, "≥", `\ge `, "∞", `\infty `,
	"∑", `\sum `, "∏", `\prod `, "∫", `\int `, "∂", `\partial `, "√", `\sqrt `,
	"∈", `\in `, "∉", `\notin `, "→", `\to `, "′", "'", "%", `\%`, "{", `\{`, "}", `\}`,
)

const superscripts = "⁰¹²³⁴⁵⁶⁷⁸⁹⁺⁻⁼⁽⁾ⁿ"
const subscripts = "₀₁₂₃₄₅₆₇₈₉₊₋₌₍₎ₙ"
const scriptValues = "0123456789+-=()n"
const mathChars = "αβγδεθλμπρσφωΔΩ−×·÷±∓≠≈≤≥∞∑∏∫∂√∈∉→′"

func FormulaCandidates(text string) string {
	var candidates []string
	for line := range strings.SplitSeq(text, "\n") {
		line = strings.TrimSpace(line)
		if strings.ContainsAny(line, "=+^_×÷±≤≥≈∑∏∫√"+superscripts+subscripts) {
			if _, err := LaTeX(line); err == nil {
				candidates = append(candidates, line)
			}
		}
	}
	return strings.Join(candidates, "\n")
}

func LaTeX(text string) (string, error) {
	if len(text) > 8192 {
		return "", errors.New("公式过长，请拆成多段转换")
	}
	if strings.TrimSpace(text) == "" {
		return "", errors.New("没有可转换的公式，请输入或从正文粘贴一行公式")
	}
	var output []string
	for line := range strings.SplitSeq(strings.TrimSpace(text), "\n") {
		if strings.TrimSpace(line) == "" {
			continue
		}
		parser := formulaParser{input: []rune(strings.TrimSpace(line))}
		result, ok := parser.sequence(0, 0)
		if !ok {
			return "", errors.New("公式包含无法可靠转换的符号或未闭合的括号，请先校对识别文字")
		}
		output = append(output, strings.TrimSpace(result))
	}
	return strings.Join(output, "\n"), nil
}

type formulaParser struct {
	input []rune
	index int
}

func (p *formulaParser) sequence(end rune, depth int) (string, bool) {
	if depth > 48 {
		return "", false
	}
	var output strings.Builder
	for p.index < len(p.input) {
		char := p.input[p.index]
		if char == end {
			p.index++
			return output.String(), true
		}
		var script, key string
		switch {
		case strings.ContainsRune(superscripts, char):
			script, key = superscripts, "^"
		case strings.ContainsRune(subscripts, char):
			script, key = subscripts, "_"
		}
		if script != "" {
			output.WriteString(key + "{")
			for p.index < len(p.input) {
				at := strings.IndexRune(script, p.input[p.index])
				if at < 0 {
					break
				}
				output.WriteByte(scriptValues[len([]rune(script[:at]))])
				p.index++
			}
			output.WriteByte('}')
			continue
		}
		if char == '^' || char == '_' || char == '√' {
			p.index++
			for p.index < len(p.input) && unicode.IsSpace(p.input[p.index]) {
				p.index++
			}
			var value string
			var ok bool
			if p.index < len(p.input) && (p.input[p.index] == '{' || p.input[p.index] == '(') {
				close := rune('}')
				if p.input[p.index] == '(' {
					close = ')'
				}
				p.index++
				value, ok = p.sequence(close, depth+1)
			} else if p.index < len(p.input) {
				value, ok = mathAtom(p.input[p.index])
				digit := p.input[p.index] >= '0' && p.input[p.index] <= '9'
				p.index++
				if digit {
					start := p.index
					for p.index < len(p.input) && p.input[p.index] >= '0' && p.input[p.index] <= '9' {
						p.index++
					}
					value += string(p.input[start:p.index])
				}
			}
			if !ok || strings.TrimSpace(value) == "" {
				return "", false
			}
			prefix := string(char)
			if char == '√' {
				prefix = `\sqrt`
			}
			output.WriteString(prefix + "{" + strings.TrimSpace(value) + "}")
			continue
		}
		p.index++
		if char == '(' || char == '[' || char == '{' {
			close := map[rune]rune{'(': ')', '[': ']', '{': '}'}[char]
			part, ok := p.sequence(close, depth+1)
			if !ok {
				return "", false
			}
			output.WriteString(mathSymbols.Replace(string(char)) + part + mathSymbols.Replace(string(close)))
			continue
		}
		if char == ')' || char == ']' || char == '}' {
			return "", false
		}
		atom, ok := mathAtom(char)
		if !ok {
			return "", false
		}
		output.WriteString(atom)
	}
	return output.String(), end == 0
}

func mathAtom(char rune) (string, bool) {
	if unicode.IsSpace(char) {
		return " ", true
	}
	if char >= 'a' && char <= 'z' || char >= 'A' && char <= 'Z' || char >= '0' && char <= '9' ||
		strings.ContainsRune("+-=*/.,!<>|%:'"+mathChars, char) {
		return mathSymbols.Replace(string(char)), true
	}
	return "", false
}
