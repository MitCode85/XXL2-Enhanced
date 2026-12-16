package main

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

// Minimal Valve KeyValues parser, supporting quoted strings, escapes, comments and nested objects.
type kv struct {
	key, val string
	children []kv
}

// A token is a string or, when brace is set, one of the two structural braces.
// A quoted "{" is a string like any other.
type vdfToken struct {
	text  string
	brace byte
}

// vdfSpace is ASCII white space only. The input is read byte by byte, and bytes
// such as 0xA0 are part of UTF-8 letters ("à" ends in one), not separators.
func vdfSpace(c byte) bool { return c == ' ' || c >= '\t' && c <= '\r' }

func tokenizeVDF(s string) ([]vdfToken, error) {
	var out []vdfToken
	for i := 0; i < len(s); {
		if vdfSpace(s[i]) {
			i++
			continue
		}
		if strings.HasPrefix(s[i:], "//") {
			for i < len(s) && s[i] != '\n' {
				i++
			}
			continue
		}
		if s[i] == '{' || s[i] == '}' {
			out = append(out, vdfToken{brace: s[i]})
			i++
			continue
		}
		if s[i] == '"' {
			i++
			var b strings.Builder
			closed := false
			for i < len(s) {
				c := s[i]
				i++
				if c == '"' {
					closed = true
					break
				}
				if c == '\\' && i < len(s) && (s[i] == '\\' || s[i] == '"') {
					c = s[i]
					i++
				}
				b.WriteByte(c)
			}
			if !closed {
				return nil, fmt.Errorf("unterminated VDF string")
			}
			out = append(out, vdfToken{text: b.String()})
			continue
		}
		start := i
		for i < len(s) && !vdfSpace(s[i]) && s[i] != '{' && s[i] != '}' {
			i++
		}
		out = append(out, vdfToken{text: s[start:i]})
	}
	return out, nil
}
func parseVDF(s string) ([]kv, error) {
	t, e := tokenizeVDF(strings.TrimPrefix(s, "\ufeff"))
	if e != nil {
		return nil, e
	}
	i := 0
	var parse func(int) ([]kv, error)
	parse = func(depth int) ([]kv, error) {
		if depth > 32 {
			return nil, fmt.Errorf("VDF nesting limit")
		}
		var out []kv
		for i < len(t) {
			if t[i].brace == '}' {
				if depth == 0 {
					return nil, fmt.Errorf("unexpected VDF close")
				}
				i++
				return out, nil
			}
			key := t[i]
			i++
			if i >= len(t) || key.brace != 0 || t[i].brace == '}' {
				return nil, fmt.Errorf("invalid VDF pair")
			}
			v := kv{key: key.text}
			if t[i].brace == '{' {
				i++
				v.children, e = parse(depth + 1)
				if e != nil {
					return nil, e
				}
			} else {
				v.val = t[i].text
				i++
			}
			out = append(out, v)
		}
		if depth != 0 {
			return nil, fmt.Errorf("unclosed VDF object")
		}
		return out, nil
	}
	return parse(0)
}
func getKV(k []kv, name string) kv {
	for _, v := range k {
		if strings.EqualFold(v.key, name) {
			return v
		}
	}
	return kv{}
}
func readVDF(path string) []kv {
	st, e := os.Stat(path)
	if e != nil || st.Size() > 16<<20 {
		return nil
	}
	b, e := os.ReadFile(path)
	if e != nil {
		return nil
	}
	v, _ := parseVDF(string(b))
	return v
}
func steamCandidates(root string) []string {
	if root == "" {
		return nil
	}
	libs := []string{root}
	for _, v := range getKV(readVDF(filepath.Join(root, "steamapps", "libraryfolders.vdf")), "libraryfolders").children {
		if len(v.children) > 0 {
			if p := getKV(v.children, "path").val; p != "" {
				libs = append(libs, p)
			}
		} else if v.val != "" && filepath.IsAbs(v.val) {
			libs = append(libs, v.val)
		}
	}
	var out []string
	for _, lib := range libs {
		app := getKV(readVDF(filepath.Join(lib, "steamapps", "appmanifest_887060.acf")), "AppState").children
		d := getKV(app, "installdir").val
		if getKV(app, "appid").val == "887060" && d != "" && filepath.Base(d) == d && d != ".." && d != "." {
			out = append(out, filepath.Join(lib, "steamapps", "common", d, exeName))
		}
	}
	return out
}
