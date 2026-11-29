package eval

import (
	"bytes"
	"context"
	"encoding/csv"
	"fmt"
	"net/url"
	"path"
	"sort"
	"strings"

	"github.com/aiviarium/heron/internal/core/resolve"
)

// nativeRequest is std/http's request: one HTTP request, through the
// run's Net capability, to a host the Permit allows.
func nativeRequest(ctx context.Context, m *Machine, args map[string]Value, decl *resolve.Node) (Value, error) {
	if m.Caps.Net == nil {
		return nil, m.errorf(decl.Decl, nil, "no requests can be sent here")
	}
	fail := func(status int64, format string, a ...any) error {
		return Thrown("HttpError", map[string]Value{"message": fmt.Sprintf(format, a...), "status": status})
	}
	raw := Str(args["url"])
	r := Request{Method: "GET", URL: raw, Headers: map[string]string{}}
	if s, ok := args["method"].(string); ok && s != "" {
		r.Method = strings.ToUpper(s)
	}
	if h, ok := args["headers"].(map[string]Value); ok {
		for k, v := range h {
			r.Headers[k] = Str(v)
		}
	}
	switch b := args["body"].(type) {
	case nil:
	case Text:
		r.Body = []byte(b.Text)
	default:
		r.Body = []byte(Str(b))
	}
	var resp Response
	for hop := 0; ; hop++ {
		u, err := url.Parse(r.URL)
		if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
			return nil, fail(0, "%s isn't an http or https URL", r.URL)
		}
		if err := m.permit(AccessNet, u.Hostname()); err != nil {
			return nil, fail(0, "%s", err.Error())
		}
		resp, err = m.Caps.Net.Do(ctx, r)
		if err != nil {
			return nil, fail(0, "%s %s: %v", r.Method, r.URL, err)
		}
		loc := header(resp.Headers, "Location")
		if !redirect(resp.Status) || loc == "" {
			break
		}
		if hop == 9 {
			return nil, fail(0, "%s %s: more than 10 redirects", r.Method, raw)
		}
		next, err := u.Parse(loc)
		if err != nil {
			return nil, fail(0, "%s %s: a redirect to %s: %v", r.Method, r.URL, loc, err)
		}
		if next.Host != u.Host {
			// Credentials go to the host they were written for, not to the
			// one it redirects to.
			for k := range r.Headers {
				if strings.EqualFold(k, "Authorization") || strings.EqualFold(k, "Cookie") {
					delete(r.Headers, k)
				}
			}
		}
		if resp.Status == 303 || (resp.Status == 301 || resp.Status == 302) && r.Method == "POST" {
			r.Method, r.Body = "GET", nil
		}
		r.URL = next.String()
	}
	headers := map[string]Value{}
	for k, v := range resp.Headers {
		headers[strings.ToLower(k)] = v
	}
	rec := &Record{Type: "Response", Fields: map[string]Value{
		"status": int64(resp.Status), "headers": headers, "body": string(resp.Body),
	}}
	if resp.Status >= 400 {
		msg := fmt.Sprintf("%s %s answered %d", r.Method, r.URL, resp.Status)
		if line := strings.TrimSpace(firstLine(string(resp.Body))); line != "" {
			msg += ": " + line
		}
		return nil, fail(int64(resp.Status), "%s", msg)
	}
	return rec, nil
}

func redirect(status int) bool {
	switch status {
	case 301, 302, 303, 307, 308:
		return true
	}
	return false
}

func header(h map[string]string, name string) string {
	for k, v := range h {
		if strings.EqualFold(k, name) {
			return v
		}
	}
	return ""
}

func firstLine(s string) string {
	if i := strings.IndexByte(s, '\n'); i >= 0 {
		s = s[:i]
	}
	if len(s) > 200 {
		s = s[:200]
	}
	return s
}

// nativeList is std/files' list: the files under a folder, as slash paths
// from it, sorted, those whose name matches the pattern when one is given.
func nativeList(_ context.Context, m *Machine, args map[string]Value, decl *resolve.Node) (Value, error) {
	if m.Caps.Files == nil {
		return nil, m.errorf(decl.Decl, nil, "no files can be listed here")
	}
	dir := Str(args["dir"])
	if err := m.permit(AccessRead, m.abs(dir)); err != nil {
		return nil, Thrown("FileError", map[string]Value{"message": err.Error(), "path": dir})
	}
	names, err := m.Caps.Files.List(m.abs(dir))
	if err != nil {
		return nil, Thrown("FileError", map[string]Value{"message": err.Error(), "path": dir})
	}
	pattern, _ := args["pattern"].(string)
	out := []Value{}
	for _, n := range names {
		if pattern != "" {
			ok, err := path.Match(pattern, path.Base(n))
			if err != nil {
				return nil, Thrown("FileError", map[string]Value{"message": "bad pattern " + pattern, "path": dir})
			}
			if !ok {
				continue
			}
		}
		out = append(out, n)
	}
	return out, nil
}

// nativeCSVDecode is std/csv's decode: the first row names the columns and
// each row after it is a map of them, or a record of the type asked for.
// Every cell is a String.
func nativeCSVDecode(_ context.Context, m *Machine, args map[string]Value, decl *resolve.Node) (Value, error) {
	r := csv.NewReader(strings.NewReader(Str(args["text"])))
	rows, err := r.ReadAll()
	if err != nil {
		return nil, Thrown("DecodeError", map[string]Value{"message": err.Error()})
	}
	out := []Value{}
	if len(rows) == 0 {
		return out, nil
	}
	head := rows[0]
	for _, row := range rows[1:] {
		mp := map[string]Value{}
		for i, cell := range row {
			if i < len(head) {
				mp[head[i]] = cell
			}
		}
		out = append(out, mp)
	}
	t, _ := args["type"].(TypeValue)
	return m.shape(out, t)
}

// nativeCSVEncode is std/csv's encode: a list of records or maps as rows,
// the columns the union of their fields in sorted order, under a header.
func nativeCSVEncode(_ context.Context, m *Machine, args map[string]Value, decl *resolve.Node) (Value, error) {
	l, ok := args["value"].([]Value)
	if !ok {
		return nil, Thrown("EncodeError", map[string]Value{"message": "csv.encode takes a list, got " + TypeName(args["value"])})
	}
	var rows []map[string]Value
	cols := map[string]bool{}
	for _, x := range l {
		var fields map[string]Value
		switch v := x.(type) {
		case *Record:
			fields = v.Fields
		case map[string]Value:
			fields = v
		default:
			return nil, Thrown("EncodeError", map[string]Value{"message": "a row is a record or a map, got " + TypeName(x)})
		}
		for k := range fields {
			cols[k] = true
		}
		rows = append(rows, fields)
	}
	head := make([]string, 0, len(cols))
	for k := range cols {
		head = append(head, k)
	}
	sort.Strings(head)
	var b bytes.Buffer
	w := csv.NewWriter(&b)
	_ = w.Write(head)
	for _, r := range rows {
		line := make([]string, len(head))
		for i, k := range head {
			if v, ok := r[k]; ok && v != nil {
				line[i] = Str(v)
			}
		}
		_ = w.Write(line)
	}
	w.Flush()
	return b.String(), nil
}
