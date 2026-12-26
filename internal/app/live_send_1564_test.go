package app

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"douyin/internal/dy"
)

// #307: a look the page never answers doesn't use up the wait, and a page
// that never gets there says what it lacked.
func TestAwaitLivePage1564(t *testing.T) {
	timeout, look, poll := livePageTimeout, livePageEvalTimeout, livePagePoll
	livePageTimeout, livePageEvalTimeout, livePagePoll = 400*time.Millisecond, 20*time.Millisecond, time.Millisecond
	t.Cleanup(func() { livePageTimeout, livePageEvalTimeout, livePagePoll = timeout, look, poll })

	looks := 0
	err := awaitLivePage(t.Context(), func(ctx context.Context, js string) (any, error) {
		if looks++; looks == 1 {
			<-ctx.Done() // navigating: the old document never answers
			return nil, ctx.Err()
		}
		if js != dy.LivePageCheck("123") {
			t.Errorf("asked %q", js)
		}
		return "ready", nil
	}, "123", false)
	if err != nil || looks != 2 {
		t.Fatalf("err = %v after %d looks, want ready on the second", err, looks)
	}

	for answer, want := range map[string]error{
		"state=complete bdms=undefined host=live.douyin.com pathMatch=true": errLivePageSigner,
		"state=loading bdms=undefined host=live.douyin.com pathMatch=true":  errLivePageLoad,
		"state=complete bdms=undefined host= pathMatch=false":               errLivePageLoad,
	} {
		if err := awaitLivePage(t.Context(), func(context.Context, string) (any, error) { return answer, nil }, "123", false); !errors.Is(err, want) {
			t.Errorf("%s: %v, want %v", answer, err, want)
		}
	}
	gifts := func(_ context.Context, js string) (any, error) {
		if strings.Contains(js, "gifts-container") {
			if !strings.Contains(js, "document.readyState === 'complete'") {
				t.Errorf("the gifts' own script wants a complete page: %q", js)
			}
			return "gifts missing", nil
		}
		return "ready", nil
	}
	if err := awaitLivePage(t.Context(), gifts, "123", true); !errors.Is(err, errLivePageGifts) {
		t.Errorf("no gift bar: %v", err)
	}
}

// #307: the wait runs again and again, the sending once: a request that the
// page reports back late, or not at all, is never made a second time.
func TestLiveCommentIsSentOnceAfterWaiting1564(t *testing.T) {
	timeout, look, poll := livePageTimeout, livePageEvalTimeout, livePagePoll
	livePageTimeout, livePageEvalTimeout, livePagePoll = time.Second, 20*time.Millisecond, time.Millisecond
	t.Cleanup(func() { livePageTimeout, livePageEvalTimeout, livePagePoll = timeout, look, poll })

	looks, sent := 0, 0
	eval := func(_ context.Context, js string) (any, error) {
		if strings.Contains(js, "/webcast/room/chat/") {
			sent++
			return nil, context.DeadlineExceeded
		}
		if looks++; looks < 5 {
			return "state=loading bdms=undefined host=live.douyin.com pathMatch=true", nil
		}
		return "ready", nil
	}
	if err := awaitLivePage(t.Context(), eval, "123", false); err != nil || sent != 0 {
		t.Fatalf("waiting: %v, sent %d", err, sent)
	}
	if _, err := dy.SendLiveComment(t.Context(), eval, dy.Live{WebRID: "123", RoomID: "456"}, "你好"); err == nil || sent != 1 {
		t.Fatalf("unanswered: %v, sent %d times, want once", err, sent)
	}
}
