package roster

import (
	"fmt"
	"regexp"
	"strconv"
	"strings"
)

var (
	pythonTrivia     = regexp.MustCompile(`^(?:[ \t\r\n\f]|#[^\r\n]*)*`)
	pythonAssignment = regexp.MustCompile(`^[A-Za-z_][A-Za-z_0-9]*[ \t]*=`)
	pythonString     = regexp.MustCompile(`^(?:"(?:[^"\\\r\n]|\\[^\r\n])*"|'(?:[^'\\\r\n]|\\[^\r\n])*')`)
)

// Read a literal dictionary as data so loading a roster never executes Python.
func parsePythonRoster(source string) ([]Entry, error) {
	s := pythonRoster{rest: strings.TrimPrefix(source, "\ufeff")}
	s.skipTrivia()
	if assignment := pythonAssignment.FindString(s.rest); assignment != "" {
		s.rest = s.rest[len(assignment):]
	}
	if !s.consume("{") {
		return nil, fmt.Errorf("学生名单应为 Python 字典，例如 STUDENTS = {\"192.168.1.10\": \"张三\"}")
	}
	var entries []Entry
	for !s.consume("}") {
		ip, err := s.readString()
		if err != nil {
			return nil, fmt.Errorf("读取学生 IP: %w", err)
		}
		if !s.consume(":") {
			return nil, fmt.Errorf("IP %q 后缺少冒号", ip)
		}
		name, err := s.readString()
		if err != nil {
			return nil, fmt.Errorf("读取 IP %q 的姓名: %w", ip, err)
		}
		entries = append(entries, Entry{IP: ip, Name: name})
		if s.consume("}") {
			break
		}
		if !s.consume(",") {
			return nil, fmt.Errorf("IP %q 的条目后缺少逗号或右花括号", ip)
		}
	}
	s.skipTrivia()
	if s.rest != "" {
		return nil, fmt.Errorf("学生字典后有多余内容")
	}
	return entries, nil
}

type pythonRoster struct {
	rest string
}

func (s *pythonRoster) skipTrivia() {
	s.rest = s.rest[len(pythonTrivia.FindString(s.rest)):]
}

func (s *pythonRoster) consume(token string) bool {
	s.skipTrivia()
	if !strings.HasPrefix(s.rest, token) {
		return false
	}
	s.rest = s.rest[len(token):]
	return true
}

func (s *pythonRoster) readString() (string, error) {
	s.skipTrivia()
	literal := pythonString.FindString(s.rest)
	if literal == "" {
		return "", fmt.Errorf("需要带引号的字符串")
	}
	s.rest = s.rest[len(literal):]
	var value strings.Builder
	for body := literal[1 : len(literal)-1]; body != ""; {
		char, _, tail, err := strconv.UnquoteChar(body, literal[0])
		if err != nil {
			return "", fmt.Errorf("字符串包含无效转义")
		}
		value.WriteRune(char)
		body = tail
	}
	return value.String(), nil
}
