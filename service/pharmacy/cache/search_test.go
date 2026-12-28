package cache

import (
	"errors"
	"fmt"
	"slices"
	"testing"

	"github.com/neu-software-practice/unmanned-hospital/pkg/errno"
)

func TestDrugNameSearchRanking(t *testing.T) {
	c := new(nameCatalog)
	for _, name := range []string{"复方阿莫西林片", "阿莫西林胶囊", "阿莫西林", "氯雷他定片", "维生素B12片"} {
		c.entries = append(c.entries, indexName(name))
	}
	for _, tc := range []struct{ terms, want []string }{
		{[]string{"阿莫西林"}, []string{"阿莫西林", "阿莫西林胶囊", "复方阿莫西林片"}},
		{[]string{"mo xi lin"}, []string{"复方阿莫西林片", "阿莫西林", "阿莫西林胶囊"}},
		{[]string{"AmXl", "阿莫"}, []string{"阿莫西林", "阿莫西林胶囊", "复方阿莫西林片"}},
		{[]string{"LÜLEI", "wssb12"}, []string{"氯雷他定片", "维生素B12片"}},
		{[]string{"lvlei", "lltd"}, []string{"氯雷他定片"}},
		{[]string{"不存在"}, nil},
	} {
		if got := c.match(tc.terms); !slices.Equal(got, tc.want) {
			t.Errorf("match %v: got %v, want %v", tc.terms, got, tc.want)
		}
	}
	for i := range 30 {
		c.entries = append(c.entries, indexName(fmt.Sprintf("测试%02d", i)))
	}
	if got := c.match([]string{"测试", "测试29"}); len(got) != 20 || got[0] != "测试29" || got[19] != "测试18" {
		t.Fatalf("bounded ranking: %v", got)
	}
}

func TestSearchUsesLiveMirrorAndInvalidatesOnRename(t *testing.T) {
	s, _, r := fixture(t)
	ctx := t.Context()
	client := NewReadClient(r.Addr())
	defer client.Close()
	mirror := s.NewMirror(client)
	if _, err := mirror.Search(ctx, []string{"amxl"}); !errors.Is(err, errno.ErrCacheUnavailable) {
		t.Fatal(err)
	}
	r.Set(ready, "1")
	d := DrugSnapshot{DrugID: 42, Name: "阿莫西林胶囊", Spec: "测试", Stock: 7, Status: 1, DataVersion: 1}
	apply := func() {
		t.Helper()
		if err := s.apply(ctx, d); err != nil {
			t.Fatal(err)
		}
	}
	search := func(term string, want ...DrugSnapshot) {
		t.Helper()
		got, err := mirror.Search(ctx, []string{term})
		if err != nil || !slices.Equal(got, want) {
			t.Fatalf("%q: %v %v", term, got, err)
		}
	}
	apply()
	if got, err := mirror.Query(ctx, []string{"阿莫", "amxl"}); err != nil || len(got) != 0 {
		t.Fatal(got, err)
	}
	search("amxl", d)
	cached := mirror.names.Load()
	d.Stock, d.Status, d.DataVersion = 0, 0, 2
	apply()
	search("amoxilin", d)
	if cached != mirror.names.Load() {
		t.Fatal("stock change rebuilt name catalog")
	}
	d.Name, d.DataVersion = "布洛芬缓释胶囊", 3
	apply()
	search("amxl")
	search("blf", d)
	r.Del(prefix + "42")
	if _, err := mirror.Search(ctx, []string{"布洛"}); !errors.Is(err, errno.ErrCacheUnavailable) {
		t.Fatal(err)
	}
}
