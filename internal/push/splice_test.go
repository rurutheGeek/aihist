package push

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestSpliceDerived(t *testing.T) {
	dir := t.TempDir()
	orig := filepath.Join(dir, "old.jsonl")
	os.WriteFile(orig, []byte(`{"type":"custom-title","sessionId":"old"}
{"type":"user","uuid":"a","parentUuid":null,"sessionId":"old","message":"\"sessionId\":\"old\""}
{"type":"assistant","uuid":"b","parentUuid":"a","sessionId":"old"}
{"type":"assistant","uuid":"s","parentUuid":"b","isSidechain":true,"sessionId":"old"}
`), 0o600)
	derived := `{"type":"derived-from","v":1,"sessionId":"new","sessions":[{"type":"claude_code_session","id":"old","via":"launch"}]}
{"type":"user","uuid":"c","parentUuid":null,"sessionId":"new"}
{"type":"assistant","uuid":"d","parentUuid":"c","sessionId":"new"}
`
	p := filepath.Join(dir, "new.jsonl")
	os.WriteFile(p, []byte(derived), 0o600)
	other := filepath.Join(dir, "other.jsonl")
	os.WriteFile(other, []byte(`{"type":"user","uuid":"x","parentUuid":null,"sessionId":"other"}`+"\n"), 0o600)

	done, err := spliceDerived(dir, "old", orig)
	if err != nil || len(done) != 1 || done[0] != p {
		t.Fatalf("%v %v", done, err)
	}
	got, _ := os.ReadFile(p)
	s := string(got)
	if !strings.HasPrefix(s, `{"type":"custom-title","sessionId":"new"}`) {
		t.Errorf("元の会話が先頭に無い:\n%s", s)
	}
	if strings.Contains(s, `"sessionId":"old"`) || !strings.Contains(s, `\"sessionId\":\"old\"`) {
		t.Errorf("sessionId の書き換え:\n%s", s)
	}
	if !strings.Contains(s, `"parentUuid":"b"`) || !strings.Contains(s, `"uuid":"c"`) {
		t.Errorf("最初の発言が元の最後の発言につながらない:\n%s", s)
	}
	if b, _ := os.ReadFile(p + ".bak-aihist"); string(b) != derived {
		t.Error("元のファイルが残らない")
	}
	if b, _ := os.ReadFile(other); strings.Contains(string(b), `"uuid":"a"`) {
		t.Error("関係ない会話につないだ")
	}
	// 2回目はつながない
	if done, _ := spliceDerived(dir, "old", orig); len(done) != 0 {
		t.Errorf("2回つないだ: %v", done)
	}
}
