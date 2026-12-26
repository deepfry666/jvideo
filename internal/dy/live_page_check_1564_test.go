package dy

import (
	"context"
	"encoding/json"
	"fmt"
	"os/exec"
	"strings"
	"testing"
)

// #307: the room page can sign once its scripts ran, seconds before the
// document is complete, and the comment's own script agrees with the wait
// before it: it sends once from a page that can sign, and never from another.
func TestLivePageCheck1564(t *testing.T) {
	node, err := exec.LookPath("node")
	if err != nil {
		t.Skip("node is needed to execute the WebView script")
	}
	var send string
	SendLiveComment(t.Context(), func(_ context.Context, js string) (any, error) {
		send = js
		return "{}", nil
	}, Live{WebRID: "123", RoomID: "456"}, "你好")
	for _, tc := range []struct{ host, path, state, bdms, want string }{
		{"live.douyin.com", "/123", "interactive", "{}", "ready"},
		{"live.douyin.com", "/123/", "complete", "{}", "ready"},
		{"live.douyin.com", "/123", "loading", "{}", "state=loading bdms=object host=live.douyin.com pathMatch=true"},
		{"live.douyin.com", "/123", "complete", "undefined", "state=complete bdms=undefined host=live.douyin.com pathMatch=true"},
		{"www.douyin.com", "/123", "complete", "{}", "state=complete bdms=object host=www.douyin.com pathMatch=true"},
		{"live.douyin.com", "/456", "complete", "{}", "state=complete bdms=object host=live.douyin.com pathMatch=false"},
	} {
		script := fmt.Sprintf(`let sent = 0;
const window = {bdms: %s}, document = {readyState: %q}, screen = {};
const navigator = {language: 'zh-CN', platform: 'test', cookieEnabled: true};
const location = {origin: "https://%s", hostname: %q, pathname: %q};
class XMLHttpRequest {
  open() {} setRequestHeader() {}
  send() { sent++; this.status = 200; this.responseText = '{}'; this.onload(); }
}
(async () => {
  const check = (() => { %s })();
  const reply = JSON.parse(await (async () => { %s })());
  console.log(JSON.stringify({check, sent, refused: !!reply.error}));
})();`, tc.bdms, tc.state, tc.host, tc.host, tc.path, LivePageCheck("123"), send)
		out, err := exec.CommandContext(t.Context(), node, "-e", script).CombinedOutput()
		if err != nil {
			t.Fatalf("%v: %s", err, out)
		}
		var got struct {
			Check   string
			Sent    int
			Refused bool
		}
		if err := json.Unmarshal([]byte(strings.TrimSpace(string(out))), &got); err != nil {
			t.Fatalf("%v: %s", err, out)
		}
		sent := 0
		if tc.want == "ready" {
			sent = 1
		}
		if got.Check != tc.want || got.Sent != sent || got.Refused == (sent == 1) {
			t.Errorf("%+v: %+v", tc, got)
		}
	}
}
