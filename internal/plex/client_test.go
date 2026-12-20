package plex

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestPlexClientBasicEndpoints(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("X-Plex-Token") != "secret-tok" {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		switch r.URL.Path {
		case "/":
			_, _ = w.Write([]byte(`{"MediaContainer":{"friendlyName":"HomePlex","version":"1.41.0","machineIdentifier":"mid-1"}}`))
		case "/library/sections":
			_, _ = w.Write([]byte(`{"MediaContainer":{"Directory":[{"key":"1","uuid":"u1","title":"Movies","type":"movie"}]}}`))
		case "/library/sections/1/all":
			_, _ = w.Write([]byte(`{"MediaContainer":{"Metadata":[{"ratingKey":"42","guid":"plex://movie/abc","type":"movie","title":"Inception","year":2010,"rating":8.8,"Rating":[{"image":"imdb://image.rating","value":8.8,"type":"audience"}],"Guid":[{"id":"imdb://tt1375666"},{"id":"tmdb://27205"}],"Media":[{"Part":[{"file":"/movies/Inception (2010)/Inception.mkv"}]}]}]}}`))
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer srv.Close()

	c := NewClient(srv.URL, "secret-tok", 10, false, "test")
	info, err := c.ServerInfo(context.Background())
	if err != nil || info.FriendlyName != "HomePlex" {
		t.Fatalf("ServerInfo: %+v err=%v", info, err)
	}

	secs, err := c.TargetSections(context.Background(), []string{"Movies"})
	if err != nil || len(secs) != 1 || secs[0].Key != "1" {
		t.Fatalf("TargetSections: %+v err=%v", secs, err)
	}

	items, err := c.SectionItems(context.Background(), "1", nil)
	if err != nil || len(items) != 1 {
		t.Fatalf("SectionItems: %+v err=%v", items, err)
	}
	ids := items[0].ExtractIDs()
	if ids.IMDB != "tt1375666" || ids.TMDB != "27205" {
		t.Errorf("ExtractIDs: %+v", ids)
	}
	if items[0].AssetName() != "Inception (2010)" {
		t.Errorf("AssetName = %q", items[0].AssetName())
	}
}
