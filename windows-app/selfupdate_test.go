package main

import (
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestVersionNewer(t *testing.T) {
	cases := []struct {
		candidate, current string
		want               bool
	}{
		{"1.4.5", "1.4.4", true},
		{"v1.5.0", "1.4.9", true},
		{"2.0.0", "1.9.9", true},
		{"1.4.4", "1.4.4", false},
		{"1.4.3", "1.4.4", false},
		{"1.3.9", "1.4.0", false},
		{"launcher@1.4.5", "1.4.4", false},
		{"", "1.4.4", false},
		{"1.4", "1.4.4", false},
	}
	for _, c := range cases {
		if got := versionNewer(c.candidate, c.current); got != c.want {
			t.Errorf("versionNewer(%q, %q) = %v, chcę %v", c.candidate, c.current, got, c.want)
		}
	}
}

func TestCheckSelfUpdateNewer(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{
			"tag_name": "v9.9.9",
			"html_url": "https://github.com/komputerowy/horizon-launcher-plus/releases/tag/v9.9.9",
			"assets": [
				{"name": "horizon-launcher-plus.exe",
				 "browser_download_url": "https://github.com/komputerowy/horizon-launcher-plus/releases/download/v9.9.9/horizon-launcher-plus.exe",
				 "size": 123}
			]
		}`))
	}))
	defer srv.Close()
	info, err := checkSelfUpdate(srv.Client(), srv.URL, launcherVersion)
	if err != nil {
		t.Fatal(err)
	}
	if info == nil || info.Version != "9.9.9" || info.DownloadURL == "" || info.ReleasePage == "" {
		t.Fatalf("info = %+v", info)
	}
}

func TestCheckSelfUpdateCurrentIsLatest(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`{"tag_name": "v` + launcherVersion + `", "html_url": "https://example.invalid", "assets": []}`))
	}))
	defer srv.Close()
	info, err := checkSelfUpdate(srv.Client(), srv.URL, launcherVersion)
	if err != nil {
		t.Fatal(err)
	}
	if info != nil {
		t.Fatalf("info = %+v, chcę nil dla bieżącej wersji", info)
	}
}
