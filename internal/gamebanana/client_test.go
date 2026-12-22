package gamebanana

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

func fake(t *testing.T, h http.HandlerFunc) *Client {
	s := httptest.NewServer(h)
	t.Cleanup(s.Close)
	c := New()
	c.Site, c.Pause = s.URL, time.Millisecond
	return c
}

func TestShapesOfTheAnswer(t *testing.T) {
	c := fake(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Query().Get("_aFilters[Generic_Game]") != "19567" || r.URL.Query().Get("_aFilters[Generic_Name]") != "contains,red" {
			t.Error("wrong request:", r.URL)
		}
		w.Write([]byte(`{"_aMetadata":{"_nRecordCount":3,"_bIsComplete":true},"_aRecords":[
			{"_idRow":1,"_sName":" A ","_tsDateAdded":"5","_aPreviewMedia":{"_aImages":[{"_sBaseUrl":"https://i/x","_sFile":"a.jpg","_sFile530":"530-90_a.jpg"}]},"_aSubmitter":{"_sName":"Me"},"_aRootCategory":{"_sName":"Skins"},"_sInitialVisibility":"hide"},
			{"_idRow":2,"_sName":"B","_tsDateAdded":5,"_tsDateUpdated":9,"_aPreviewMedia":[],"_aSubmitter":[],"_nLikeCount":null,"_aContentRatings":[]},
			"nonsense"]}`))
	})
	p, err := c.List(context.Background(), Query{Search: " red, "})
	if err != nil || len(p.Mods) != 2 || p.More || p.Total != 3 {
		t.Fatal(p, err)
	}
	a, b := p.Mods[0], p.Mods[1]
	if a.Name != "A" || a.Updated != 5 || a.Image != "https://i/x/530-90_a.jpg" || a.Category != "Skins" || a.Folder != "Other Misc" || !a.Adult || b.Adult || b.Updated != 9 {
		t.Errorf("%+v %+v", a, b)
	}
}

func TestRetriesSharingAndOldAnswers(t *testing.T) {
	var n atomic.Int32
	var mode atomic.Value
	mode.Store("busy twice")
	c := fake(t, func(w http.ResponseWriter, r *http.Request) {
		k := n.Add(1)
		switch mode.Load() {
		case "busy twice":
			switch k {
			case 1:
				w.WriteHeader(http.StatusServiceUnavailable)
				return
			case 2:
				return // an empty answer
			}
		case "down":
			w.Write([]byte("<html>Just a moment</html>"))
			return
		case "gone":
			http.NotFound(w, r)
			return
		}
		time.Sleep(20 * time.Millisecond)
		w.Write([]byte(`{"_idRow":4,"_sName":"A"}`))
	})
	var wg sync.WaitGroup
	for range 10 {
		wg.Go(func() {
			if m, err := c.Mod(context.Background(), 4, false); err != nil || m.Name != "A" {
				t.Error(m, err)
			}
		})
	}
	wg.Wait()
	if n.Load() != 3 {
		t.Error("requests:", n.Load())
	}
	mode.Store("down")
	if m, err := c.Mod(context.Background(), 4, true); err != nil || m.Name != "A" {
		t.Error("the old answer is not used:", err)
	}
	if _, err := c.Mod(context.Background(), 5, false); !errors.Is(err, ErrBusy) {
		t.Error(err)
	}
	mode.Store("gone")
	if _, err := c.Mod(context.Background(), 6, false); !errors.Is(err, ErrGone) {
		t.Error(err)
	}
}

func TestCategoriesAndAddresses(t *testing.T) {
	cs := ParseCategories([]byte(`{"_aCategories":[{"_idRow":1,"_sName":"Skins","_nItemCount":9,"_aChildren":[{"_sName":"Anna","_sProfileUrl":"https://gamebanana.com/mods/cats/7","_sIconUrl":"https://images.gamebanana.com/a.png"}]},{"_idRow":2,"_sName":"UI"}]}`))
	if len(cs) != 2 || len(cs[0].Kids) != 1 || cs[0].Kids[0].ID != 7 || cs[1].Name != "UI" {
		t.Errorf("%+v", cs)
	}
	for in, want := range map[string]int{"https://gamebanana.com/mods/12": 12, "https://gamebanana.com/mods/12/?x=1": 12, "https://gamebanana.com/tools/12": 0, "https://evil.com/mods/12": 0, "": 0} {
		if ModID(in) != want {
			t.Error(in, ModID(in))
		}
	}
	c := New()
	for in, want := range map[string]bool{"https://gamebanana.com/dl/1": true, "https://files.gamebanana.com/a": true, "http://gamebanana.com/dl/1": false,
		"https://gamebanana.com.evil.com/a": false, "https://evilgamebanana.com/a": false, "https://gamebanana.com@evil.com/a": false} {
		if c.trusted(in) != want {
			t.Error(in)
		}
	}
}

func TestSeveralWords(t *testing.T) {
	c := fake(t, func(w http.ResponseWriter, r *http.Request) {
		switch q := r.URL.Query(); q.Get("_aFilters[Generic_Name]") + q.Get("_sSearchString") {
		case "contains,miyabi":
			w.Write([]byte(`{"_aMetadata":{"_nRecordCount":2,"_bIsComplete":true},"_aRecords":[{"_idRow":1,"_sName":"Miyabi Bunny","_tsDateAdded":1},{"_idRow":2,"_sName":"Miyabi","_tsDateAdded":2}]}`))
		case "contains,bunny":
			w.Write([]byte(`{"_aMetadata":{"_nRecordCount":3,"_bIsComplete":true},"_aRecords":[{"_idRow":1,"_sName":"Miyabi Bunny","_tsDateAdded":1},{"_idRow":3,"_sName":"Sweet Bunny","_tsDateAdded":3,"_aSubCategory":{"_sName":"Hoshimi Miyabi"}},{"_idRow":4,"_sName":"Bunny","_tsDateAdded":4}]}`))
		case "miyaby bunni":
			w.Write([]byte(`{"_aMetadata":{"_nRecordCount":99},"_aRecords":[{"_idRow":1,"_sName":"Miyabi Bunny"}]}`))
		default:
			w.Write([]byte(`{"_aMetadata":{"_nRecordCount":0,"_bIsComplete":true},"_aRecords":[]}`))
		}
	})
	p, err := c.List(context.Background(), Query{Search: "Bunny MIYABI"})
	if err != nil || len(p.Mods) != 2 || p.Mods[0].ID != 3 || p.Mods[1].ID != 1 || p.Similar {
		t.Error(p, err)
	}
	if p, err = c.List(context.Background(), Query{Search: "miyaby bunni"}); err != nil || len(p.Mods) != 1 || !p.Similar || p.More {
		t.Error(p, err)
	}
}

func TestDeletedModsDoNotBreakTheList(t *testing.T) {
	c := fake(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Query().Get("_csvRowIds") != "5,7" {
			w.WriteHeader(http.StatusBadRequest)
			w.Write([]byte(`{"_sErrorCode":"INPUT_ERRORS","_aErrorData":{"_csvRowIds":{"_sErrorMessage":"Record Mod.6 doesn't exist"}}}`))
			return
		}
		w.Write([]byte(`[{"_idRow":5,"_sName":"A","_bIsNsfw":true},{"_idRow":7,"_sName":"B"}]`))
	})
	cards, err := c.Many(context.Background(), []int{5, 6, 7}, false)
	if err != nil || len(cards) != 2 || !cards[0].Adult {
		t.Error(cards, err)
	}
	if cards, err := c.Many(context.Background(), []int{6}, false); err != nil || len(cards) != 0 {
		t.Error(cards, err)
	}
}

func TestAFreshCheckAsksAgain(t *testing.T) {
	n, down := 0, false
	c := fake(t, func(w http.ResponseWriter, r *http.Request) {
		if down {
			w.WriteHeader(http.StatusForbidden)
			return
		}
		n++
		fmt.Fprintf(w, `[{"_idRow":5,"_sName":"A","_tsDateUpdated":%d}]`, n)
	})
	for i, fresh := range []bool{false, false, true} {
		cards, err := c.Many(context.Background(), []int{5}, fresh)
		if want := int64(i/2 + 1); err != nil || len(cards) != 1 || cards[0].Updated != want {
			t.Error(i, cards, err)
		}
	}
	down = true
	if cards, err := c.Many(context.Background(), []int{5}, true); err == nil {
		t.Error("an old answer was given as a new one", cards)
	}
}
