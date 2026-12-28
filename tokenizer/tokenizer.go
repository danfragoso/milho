package tokenizer

import (
	"errors"
	"fmt"
	"strings"
)

// Tokenize splits source into tokens. It keeps no state between calls, so
// it is safe to use from several goroutines.
func Tokenize(rawString string) ([]*Token, error) {
	s := createSource(rawString)

	var currentChar rune = s.CurrChar()
	var tokenBuffer string
	var tokens []*Token

	var openString bool
	var openComment bool
	// escaped is true right after a backslash inside a string, so the next
	// character (a quote or another backslash) is taken literally.
	var escaped bool

	pos := &position{line: 1, column: 1}

	for currentChar != NULL_CHAR {
		if isParenthesis(currentChar) || isSingleQuote(currentChar) {
			tokenBuffer = string(currentChar)
		} else {
			for openComment || openString || !isWhiteSpace(currentChar) {
				if openString {
					switch {
					case escaped:
						escaped = false
					case isBackslash(currentChar):
						escaped = true
					case isDoubleQuote(currentChar):
						openString = false
					}
				} else if !openComment && isDoubleQuote(currentChar) {
					openString = true
				} else if isCommentStart(currentChar) {
					openComment = true
				}

				tokenBuffer += string(currentChar)

				// A comment runs to the end of its line, parentheses included
				if openComment && isNewLine(currentChar) {
					openComment = false
					break
				}

				if s.PeekNextChar() == NULL_CHAR {
					break
				}

				if isParenthesis(s.PeekNextChar()) && !openString && !openComment {
					break
				}

				pos.advance(currentChar)
				currentChar = s.NextChar()
			}
		}

		if openString {
			return nil, fmt.Errorf("Syntax error: unterminated string starting with %s\nLine: %d", firstLine(tokenBuffer), pos.line)
		}

		if tokenBuffer != "" {
			currentToken, err := generateToken(tokenBuffer, pos.line, pos.column)
			if err != nil {
				lineMarker := fmt.Sprintf(" %d:", pos.line)

				errStr := fmt.Sprintf("Syntax error: %s \n", err.Error())
				errStr += fmt.Sprintf("%s %s\n", lineMarker, strings.Split(rawString, "\n")[pos.line-1])
				errStr += buildIndicator(tokenBuffer, int(pos.column-1)+len(lineMarker)-1)
				errStr += fmt.Sprintf("Line: %d, Column: %d", pos.line, pos.column)
				return nil, errors.New(errStr)
			}

			tokens = append(tokens, currentToken)
		}

		tokenBuffer = ""

		pos.advance(currentChar)
		currentChar = s.NextChar()
	}

	return tokens, nil
}

type position struct {
	line   uint64
	column uint64
}

func (p *position) advance(currentChar rune) {
	if currentChar == NEWLINE_CHAR {
		p.line++
		p.column = 1
	} else {
		p.column++
	}
}

func firstLine(s string) string {
	if i := strings.Index(s, "\n"); i >= 0 {
		return s[:i] + "..."
	}
	return s
}

func buildIndicator(indicator string, offset int) string {
	indicator = strings.Repeat("^", len(indicator))
	return strings.Repeat(" ", offset) + indicator + "\n"
}
