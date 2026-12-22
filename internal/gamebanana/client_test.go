package gamebanana

import (
	"context"
	"errors"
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
		if r.URL.Query().Get("_aFilters[Generic_Game]") != "19567" || r.URL.Query().Get("_aFilters[Generic_Name]") != "contains,red coat" {
			t.Error("wrong request:", r.URL)
		}
		w.Write([]byte(`{"_aMetadata":{"_nRecordCount":3,"_bIsComplete":true},"_aRecords":[
			{"_idRow":1,"_sName":" A ","_tsDateAdded":"5","_aPreviewMedia":{"_aImages":[{"_sBaseUrl":"https://i/x","_sFile":"a.jpg","_sFile530":"530-90_a.jpg"}]},"_aSubmitter":{"_sName":"Me"},"_aRootCategory":{"_sName":"Skins"},"_bHasContentRatings":true},
			{"_idRow":2,"_sName":"B","_tsDateAdded":5,"_tsDateUpdated":9,"_aPreviewMedia":[],"_aSubmitter":[],"_nLikeCount":null,"_aContentRatings":[]},
			"nonsense"]}`))
	})
	p, err := c.List(context.Background(), Query{Search: " red,  coat "})
	if err != nil || len(p.Mods) != 2 || p.More || p.Total != 3 {
		t.Fatal(p, err)
	}
	a, b := p.Mods[0], p.Mods[1]
	if a.Name != "A" || a.Updated != 5 || a.Image != "https://i/x/530-90_a.jpg" || a.Category != "Skins" || !a.Adult || b.Adult || b.Updated != 9 {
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
