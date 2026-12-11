package push

import (
	"bufio"
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
)

// Claude Code のデスクトップアプリは、会話のファイルが手元に無いのを見つけると、次の発言から
// 前の文脈の無い新しい会話を始め、その先頭に元の会話から派生したことを書く
// （{"type":"derived-from","sessions":[{"id":"<元の会話>",...}]}）。この判断はアプリ側に残るので、
// あとから元のファイルを戻してもアプリは新しい会話を開く。そこで、戻した元の会話を新しい会話の
// 先頭に入れ、新しい会話の最初の発言を元の会話の最後の発言の続きにつなぐ。

// spliceDerived は dir の中で ext から派生した会話に、元の会話 orig をつなぐ。つないだファイルを返す。
// 元のファイルは <名前>.bak-aihist に残す。
func spliceDerived(dir, ext, orig string) ([]string, error) {
	src, err := os.ReadFile(orig)
	if err != nil {
		return nil, err
	}
	leaf, first, last := "", "", ""
	for _, l := range lines(src) {
		var m struct {
			Type      string `json:"type"`
			UUID      string `json:"uuid"`
			Leaf      string `json:"leafUuid"`
			Sidechain bool   `json:"isSidechain"`
		}
		if json.Unmarshal(l, &m) != nil {
			continue
		}
		// Claude Code が覚えている会話の末尾
		if m.Type == "last-prompt" && m.Leaf != "" {
			last = m.Leaf
		}
		if m.UUID != "" && !m.Sidechain {
			if first == "" {
				first = m.UUID
			}
			leaf = m.UUID
		}
	}
	if last != "" && bytes.Contains(src, []byte(`"uuid":"`+last+`"`)) {
		leaf = last
	}
	if leaf == "" {
		return nil, nil
	}
	names, _ := filepath.Glob(filepath.Join(dir, "*.jsonl"))
	var done []string
	for _, p := range names {
		if p == orig {
			continue
		}
		id := strings.TrimSuffix(filepath.Base(p), ".jsonl")
		ok, err := spliceOne(p, id, ext, src, first, leaf)
		if err != nil {
			return done, err
		}
		if ok {
			done = append(done, p)
		}
	}
	return done, nil
}

func lines(b []byte) [][]byte {
	var out [][]byte
	for _, l := range bytes.Split(b, []byte("\n")) {
		if len(bytes.TrimSpace(l)) > 0 {
			out = append(out, l)
		}
	}
	return out
}

func derivedFrom(line []byte, ext string) bool {
	var d struct {
		Type     string `json:"type"`
		Sessions []struct {
			ID string `json:"id"`
		} `json:"sessions"`
	}
	if json.Unmarshal(line, &d) != nil || d.Type != "derived-from" {
		return false
	}
	for _, s := range d.Sessions {
		if s.ID == ext {
			return true
		}
	}
	return false
}

func spliceOne(p, id, ext string, src []byte, first, leaf string) (bool, error) {
	f, err := os.Open(p)
	if err != nil {
		return false, err
	}
	r := bufio.NewReader(f)
	head, _ := r.ReadBytes('\n')
	f.Close()
	if !derivedFrom(bytes.TrimSpace(head), ext) {
		return false, nil
	}
	cur, err := os.ReadFile(p)
	if err != nil {
		return false, err
	}
	// 一度つないだものはつながない
	if bytes.Contains(cur, []byte(`"uuid":"`+first+`"`)) {
		return false, nil
	}
	var out bytes.Buffer
	old := []byte(`"sessionId":"` + ext + `"`)
	now := []byte(`"sessionId":"` + id + `"`)
	for _, l := range lines(src) {
		out.Write(bytes.ReplaceAll(l, old, now))
		out.WriteByte('\n')
	}
	joined := false
	for _, l := range lines(cur) {
		if !joined {
			var m map[string]json.RawMessage
			if json.Unmarshal(l, &m) == nil && len(m["uuid"]) > 0 && string(m["parentUuid"]) == "null" && string(m["isSidechain"]) != "true" {
				m["parentUuid"], _ = json.Marshal(leaf)
				if b, err := json.Marshal(m); err == nil {
					l, joined = b, true
				}
			}
		}
		out.Write(l)
		out.WriteByte('\n')
	}
	if !joined {
		return false, nil
	}
	bak := p + ".bak-aihist"
	if _, err := os.Stat(bak); os.IsNotExist(err) {
		if err := os.WriteFile(bak, cur, 0o600); err != nil {
			return false, err
		}
	}
	tmp, err := os.CreateTemp(filepath.Dir(p), ".aihist-*")
	if err != nil {
		return false, err
	}
	defer os.Remove(tmp.Name())
	if _, err := tmp.Write(out.Bytes()); err != nil {
		tmp.Close()
		return false, err
	}
	if err := tmp.Close(); err != nil {
		return false, err
	}
	// 読んでいる間にアプリが書き足していたら、つなぎ直さずに止める
	if st, err := os.Stat(p); err != nil || st.Size() != int64(len(cur)) {
		return false, nil
	}
	return true, os.Rename(tmp.Name(), p)
}
