package provider

import "testing"

// A search API's key is made for the host it was saved at: changing the
// path keeps it, changing the scheme or host clears it and saves the API
// without one (not ready until its new host's key is given), and a key
// given for the new host is kept.
func TestSearchAPIKeyClearedWhenHostMoves(t *testing.T) {
	probeHome(t)
	const key = "tvly-dev-0123456789abcdef"
	if err := SetSearchAPI(SearchAPI{Vendor: "tavily", Key: key, URL: "https://search.example.com"}); err != nil {
		t.Fatal(err)
	}
	// a path change alone is the same host
	if err := SetSearchAPI(SearchAPI{Vendor: "tavily", URL: "https://search.example.com/other"}); err != nil {
		t.Fatal(err)
	}
	got := StoredSearchAPIs()
	if len(got) != 1 || got[0].Key != key || got[0].Base() != "https://search.example.com/other" {
		t.Fatalf("a path change dropped the key: %+v", got)
	}
	// another scheme or host is another place; saved without the key
	if err := SetSearchAPI(SearchAPI{Vendor: "tavily", URL: "http://search.example.com"}); err != nil {
		t.Fatal(err)
	}
	got = StoredSearchAPIs()
	if len(got) != 1 || got[0].Key != "" || got[0].Base() != "http://search.example.com" {
		t.Fatalf("the moved address kept the key: %+v", got)
	}
	if as := SearchAPIs(); len(as) != 0 {
		t.Fatalf("a search API with no key is asked: %+v", as)
	}
	// a key given for the new host is kept
	if err := SetSearchAPI(SearchAPI{Vendor: "tavily", Key: "tvly-dev-new", URL: "http://search.example.com"}); err != nil {
		t.Fatal(err)
	}
	if got := StoredSearchAPIs(); got[0].Key != "tvly-dev-new" {
		t.Fatalf("the new host's key was not kept: %+v", got)
	}
	// the old key sent back with a moved address is still the old host's
	if err := SetSearchAPI(SearchAPI{Vendor: "tavily", Key: "tvly-dev-new", URL: "https://third.example.com"}); err != nil {
		t.Fatal(err)
	}
	if got := StoredSearchAPIs(); got[0].Key != "" || got[0].Base() != "https://third.example.com" {
		t.Fatalf("the old key followed to a new host: %+v", got)
	}
	// a pasted list keeps the new host's key and drops the old one
	if err := SetSearchAPI(SearchAPI{Vendor: "tavily", Key: "tvly-third", URL: "https://third.example.com"}); err != nil {
		t.Fatal(err)
	}
	if err := SetSearchAPI(SearchAPI{Vendor: "tavily", Key: "tvly-third,tvly-new", URL: "https://fourth.example.com"}); err != nil {
		t.Fatal(err)
	}
	if got := StoredSearchAPIs()[0]; got.Key != "tvly-new" || got.Base() != "https://fourth.example.com" {
		t.Fatalf("a pasted old key followed to a new host: %+v", got)
	}
	// a backup or a sync naming another host keeps no key from here
	if err := SetSearchAPI(SearchAPI{Vendor: "exa", Key: "exa-here", URL: "https://a.example.com"}); err != nil {
		t.Fatal(err)
	}
	if err := RestoreSearchAPIs([]SearchAPI{{Vendor: "exa", URL: "https://b.example.com"}}); err != nil {
		t.Fatal(err)
	}
	exa, found := SearchAPI{}, false
	for _, a := range StoredSearchAPIs() {
		if a.Vendor == "exa" {
			exa, found = a, true
		}
	}
	if !found || exa.Key != "" || exa.Base() != "https://b.example.com" {
		t.Fatalf("a restore carried the key to a new host: %+v", exa)
	}
	// the same host keeps it
	if err := SetSearchAPI(SearchAPI{Vendor: "exa", Key: "exa-here", URL: "https://b.example.com"}); err != nil {
		t.Fatal(err)
	}
	if err := MirrorSearchAPIs([]SearchAPI{{Vendor: "exa", URL: "https://b.example.com/other"}}); err != nil {
		t.Fatal(err)
	}
	exa, found = SearchAPI{}, false
	for _, a := range StoredSearchAPIs() {
		if a.Vendor == "exa" {
			exa, found = a, true
		}
	}
	if !found || exa.Key != "exa-here" || exa.Base() != "https://b.example.com/other" {
		t.Fatalf("a sync dropped the key on the same host: %+v", exa)
	}
}
