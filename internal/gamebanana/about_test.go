package gamebanana

import (
	"context"
	"fmt"
	"net/http"
	"slices"
	"testing"
)

func TestWords(t *testing.T) {
	kid := func(id int, n string) Category { return Category{ID: id, Name: n} }
	cats := []Category{{ID: 1, Name: "Character Skins", Kids: []Category{kid(2, "Anby Demara"), kid(3, "Nicole Demara"), kid(4, "Soldier 0 Anby"),
		kid(5, "Alexandrina Sebastiane"), kid(6, "Hoshimi Miyabi"), kid(7, "Soldier 11"), kid(8, "Robin")}}}
	for id, want := range map[int][]string{2: {"anby"}, 3: {"nicole"}, 4: {"soldier 0", "s0"}, 5: {"rina", "alexandrina", "sebastiane"}, 6: {"hoshimi", "miyabi"}, 7: {"soldier 11", "s11"}, 8: {"robin"}, 99: nil} {
		if got := Words(cats, id); !slices.Equal(got, want) {
			t.Error(id, got, want)
		}
	}
	for text, want := range map[string]bool{"UI-Rina [v2]": true, "Furina UI": false, "AlexandrinaUI": true} {
		if mentions(text, []string{"rina", "alexandrina"}) != want {
			t.Error(text)
		}
	}
}

func TestAboutReadsTheWholeCategory(t *testing.T) {
	c := fake(t, func(w http.ResponseWriter, r *http.Request) {
		q := r.URL.Query()
		if q.Get("_aFilters[Generic_Category]") != "30395" || q.Get("_aFilters[Generic_Name]") != "" {
			t.Error("wrong request:", r.URL)
		}
		p := q.Get("_nPage")
		fmt.Fprintf(w, `{"_aMetadata":{"_nRecordCount":120},"_aRecords":[{"_idRow":%s1,"_sName":"Miyabi UI %s"},{"_idRow":%s2,"_sName":"Other"},{"_idRow":9,"_sName":"Miyabi twice"}]}`, p, p, p)
	})
	p, err := c.About(context.Background(), Query{Category: 30395}, []string{"miyabi"})
	if err != nil || len(p.Mods) != 4 || p.Total != 4 || p.More || p.Mods[0].ID != 11 || p.Mods[3].ID != 31 {
		t.Error(p, err)
	}
	if p, err = c.About(context.Background(), Query{Category: 30395, Search: "ui 2"}, []string{"miyabi"}); err != nil || len(p.Mods) != 1 {
		t.Error(p, err)
	}
}
