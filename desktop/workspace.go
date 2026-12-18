package main

import (
	"context"
	"fmt"
	"io"
	"os"
	"path"
	"sort"
	"strings"
	"unicode"
)

type inventory struct {
	files, dirs             int
	partial                 bool
	langs                   map[string]int
	entries, tests, folders []string
}

var languages = map[string]string{".rs": "Rust", ".go": "Go", ".ts": "TypeScript", ".tsx": "TypeScript", ".js": "JavaScript", ".mjs": "JavaScript", ".jsx": "JavaScript", ".css": "CSS", ".html": "HTML", ".py": "Python", ".cs": "C#", ".cpp": "C++", ".c": "C", ".kt": "Kotlin", ".swift": "Swift", ".rb": "Ruby", ".java": "Java", ".vue": "Vue", ".svelte": "Svelte"}
var entryNames = map[string]bool{"cargo.toml": true, "go.mod": true, "package.json": true, "pyproject.toml": true, "requirements.txt": true, "main.rs": true, "main.go": true, "main.py": true, "app.py": true, "main.ts": true, "main.tsx": true, "index.html": true, "cmakelists.txt": true, "makefile": true, "readme.md": true}

func visible(n string) bool {
	low := strings.ToLower(n)
	if strings.HasPrefix(n, ".") || strings.Contains(n, "`") || strings.ContainsAny(n, "\r\n") || strings.IndexFunc(n, func(r rune) bool { return unicode.IsControl(r) || unicode.Is(unicode.Cf, r) }) >= 0 {
		return false
	}
	for _, v := range []string{"node_modules", "target", "vendor", "dist", "build", "out", "__pycache__", "coverage", "credentials.json", "credentials", "secrets", "private", "secrets.json", "id_rsa", "id_ed25519"} {
		if low == v {
			return false
		}
	}
	for _, v := range []string{".pem", ".key", ".p12", ".pfx", ".env", ".kdbx"} {
		if strings.HasSuffix(low, v) {
			return false
		}
	}
	return true
}
func scanProject(ctx context.Context, p project) (inventory, error) {
	inv := inventory{langs: map[string]int{}}
	root, e := os.OpenRoot(p.Path)
	if e != nil {
		return inv, e
	}
	defer root.Close()
	type dir struct {
		rel   string
		depth int
	}
	q := []dir{{".", 0}}
	visited := 0
	for len(q) > 0 && visited < 650 {
		if e := ctx.Err(); e != nil {
			return inv, e
		}
		item := q[0]
		q = q[1:]
		d, e := root.Open(item.rel)
		if e != nil {
			inv.partial = true
			continue
		}
		list, e := d.ReadDir(151)
		d.Close()
		if e != nil && e != io.EOF {
			inv.partial = true
		}
		if len(list) > 150 {
			list = list[:150]
			inv.partial = true
		}
		sort.Slice(list, func(i, j int) bool { return list[i].Name() < list[j].Name() })
		for _, de := range list {
			visited++
			if visited > 650 {
				inv.partial = true
				break
			}
			n := de.Name()
			if !visible(n) || de.Type()&os.ModeSymlink != 0 {
				continue
			}
			rel := path.Join(item.rel, n)
			low := strings.ToLower(n)
			if de.IsDir() {
				inv.dirs++
				if item.depth == 0 && len(inv.folders) < 8 {
					inv.folders = append(inv.folders, n+"/")
				}
				if low == "test" || low == "tests" || low == "spec" || low == "__tests__" {
					if len(inv.tests) < 9 {
						inv.tests = append(inv.tests, rel+"/")
					}
				}
				if item.depth < 2 {
					q = append(q, dir{rel, item.depth + 1})
				} else {
					inv.partial = true
				}
				continue
			}
			if !de.Type().IsRegular() {
				continue
			}
			inv.files++
			if l := languages[strings.ToLower(path.Ext(n))]; l != "" {
				inv.langs[l]++
			}
			if entryNames[low] && len(inv.entries) < 12 {
				inv.entries = append(inv.entries, rel)
			}
			if (strings.HasSuffix(low, "_test.go") || strings.HasPrefix(low, "test_") || strings.Contains(low, ".test.") || strings.Contains(low, ".spec.")) && len(inv.tests) < 9 {
				inv.tests = append(inv.tests, rel)
			}
		}
	}
	if len(q) > 0 {
		inv.partial = true
	}
	return inv, nil
}
func bulleted(list []string, empty string) string {
	if len(list) == 0 {
		return empty
	}
	out := []string{}
	for _, s := range list {
		out = append(out, "- `"+s+"`")
	}
	return strings.Join(out, "\n")
}
func localAnswer(ctx context.Context, p project, action string) (string, error) {
	inv, e := scanProject(ctx, p)
	if e != nil {
		return "", e
	}
	note := "Chỉ xem tên mục, không mở nội dung tệp. Giới hạn: 3 cấp, 650 mục; bỏ qua thư mục ẩn, phụ thuộc và liên kết."
	var body string
	switch action {
	case "overview":
		type count struct {
			k string
			n int
		}
		cs := []count{}
		for k, n := range inv.langs {
			cs = append(cs, count{k, n})
		}
		sort.Slice(cs, func(i, j int) bool {
			if cs[i].n == cs[j].n {
				return cs[i].k < cs[j].k
			}
			return cs[i].n > cs[j].n
		})
		ls := []string{}
		for _, c := range cs {
			if len(ls) == 4 {
				break
			}
			ls = append(ls, fmt.Sprintf("%s (%d)", c.k, c.n))
		}
		body = fmt.Sprintf("## Tổng quan thư mục\nĐã thấy %d tệp và %d thư mục con trong phạm vi khảo sát.", inv.files, inv.dirs)
		if len(ls) > 0 {
			body += "\n\n**Ngôn ngữ theo phần mở rộng**\n" + strings.Join(ls, " · ")
		}
		if len(inv.folders) > 0 {
			body += "\n\n**Thư mục cấp đầu**\n" + bulleted(inv.folders, "")
		}
	case "entry":
		body = "## Điểm bắt đầu\nTài liệu, cấu hình dự án và tệp đầu vào tìm được theo tên:\n\n" + bulleted(inv.entries, "Chưa thấy tên tệp đầu vào quen thuộc trong phạm vi khảo sát.")
	case "tests":
		body = "## Dấu vết kiểm thử\nThư mục và tệp có tên kiểm thử:\n\n" + bulleted(inv.tests, "Chưa thấy tên tệp kiểm thử quen thuộc. Điều này không có nghĩa dự án không có test.") + "\n\nStudio không chạy các tệp này."
	default:
		return "", fmt.Errorf("unknown local action")
	}
	if inv.partial {
		note += " Kết quả có thể chưa đầy đủ."
	}
	return body + "\n\n" + note, nil
}
