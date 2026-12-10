package integration_test

import (
	"archive/zip"
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/binary"
	"encoding/hex"
	"encoding/json"
	"net/http"
	"net/http/cookiejar"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/hyperion-cs/appleseum/applekit/ipa"

	"appleseum/backend/internal/account"
	server "appleseum/backend/internal/app"
	"appleseum/backend/internal/db"
	"appleseum/backend/internal/session"
	"appleseum/backend/internal/storeclient"
	"appleseum/backend/internal/storeindex"
	"appleseum/backend/internal/wire"
)

func buildStoreFixtureIpa(t *testing.T, bundle, name, version, build string) ([]byte, string) {
	t.Helper()
	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	plist := `<plist><dict><key>CFBundleIdentifier</key><string>` + bundle + `</string><key>CFBundleDisplayName</key><string>` + name + `</string><key>CFBundleVersion</key><string>` + build + `</string><key>CFBundleShortVersionString</key><string>` + version + `</string><key>MinimumOSVersion</key><string>15.0</string><key>CFBundleExecutable</key><string>App</string></dict></plist>`
	w, err := zw.Create("Payload/App.app/Info.plist")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := w.Write([]byte(plist)); err != nil {
		t.Fatal(err)
	}
	macho := make([]byte, 32)
	binary.LittleEndian.PutUint32(macho[0:4], 0xfeedfacf)
	binary.LittleEndian.PutUint32(macho[4:8], 0x0100000c)
	binary.LittleEndian.PutUint32(macho[12:16], 2)
	ew, err := zw.Create("Payload/App.app/App")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := ew.Write(macho); err != nil {
		t.Fatal(err)
	}
	if err := zw.Close(); err != nil {
		t.Fatal(err)
	}
	raw := buf.Bytes()
	sum := sha256.Sum256(raw)
	return raw, hex.EncodeToString(sum[:])
}

func startStoreUpstream(t *testing.T, ipaBytes []byte, ipaSha string) *httptest.Server {
	t.Helper()
	var srv *httptest.Server
	srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/index.v2.zip":
			idx := storeindex.Index{
				Version:   storeindex.FormatVersion,
				ReleaseId: "2026-12-05-001",
				Store: storeindex.StoreMeta{
					Id:       storeindex.DefStoreId,
					Name:     storeindex.DefStoreName,
					FilesUrl: srv.URL + "/files",
				},
				Bundles: []storeindex.Bundle{{
					Id:            "com.example.storeapp",
					AppStoreId:    999_001,
					Name:          "Store App",
					DeveloperName: "Store Dev",
					Versions: []storeindex.Version{{
						Version:    "1.5",
						Build:      "15",
						MinOs:      "15.0",
						ReleasedAt: "2026-12-01T10:00:00Z",
						CdHash:     strings.Repeat("d", 40),
						File:       storeindex.AssetFile{Path: "2026-12-05-001/app.ipa", Size: uint64(len(ipaBytes)), Sha256: ipaSha},
					}},
				}},
			}
			raw, _, err := storeindex.BuildIndexZip(idx)
			if err != nil {
				http.Error(w, err.Error(), http.StatusInternalServerError)
				return
			}
			_, _ = w.Write(raw)
		case "/files/2026-12-05-001/app.ipa":
			_, _ = w.Write(ipaBytes)
		default:
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(srv.Close)
	return srv
}

func apiJson(t *testing.T, client *http.Client, baseUrl, csrf, method, path string, body any, wantStatus int, out any) {
	t.Helper()
	var reader *bytes.Reader
	if body != nil {
		raw, err := json.Marshal(body)
		if err != nil {
			t.Fatal(err)
		}
		reader = bytes.NewReader(raw)
	} else {
		reader = bytes.NewReader(nil)
	}
	req, err := http.NewRequest(method, baseUrl+path, reader)
	if err != nil {
		t.Fatal(err)
	}
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	if csrf != "" && method != http.MethodGet && method != http.MethodHead {
		req.Header.Set("X-CSRF-Token", csrf)
	}
	resp, err := client.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != wantStatus {
		t.Fatalf("%s %s: status=%d want=%d", method, path, resp.StatusCode, wantStatus)
	}
	if out != nil {
		if err := json.NewDecoder(resp.Body).Decode(out); err != nil {
			t.Fatal(err)
		}
	}
}

func TestStoreRoutesLocalUnauthenticatedAndPublicService(t *testing.T) {
	ipaBytes, ipaSha := buildStoreFixtureIpa(t, "com.example.storeapp", "Store App", "1.5", "15")
	upstream := startStoreUpstream(t, ipaBytes, ipaSha)

	// 1. Local mode without Apple sign-in: store catalog, download, and details source work.
	localDir := t.TempDir()
	if err := os.MkdirAll(filepath.Join(localDir, "packages"), 0o700); err != nil {
		t.Fatal(err)
	}
	localApp, err := newTestServer(server.Config{
		DataDir: localDir,
		StoreSources: []storeclient.StoreConfig{{
			Id:       storeindex.DefStoreId,
			Name:     storeindex.DefStoreName,
			IndexUrl: upstream.URL + "/index.v2.zip",
		}},
		StoreHttpClient: upstream.Client(),
	})
	if err != nil {
		t.Fatal(err)
	}
	defer localApp.Close()

	localSrv := httptest.NewServer(localApp.Handler())
	defer localSrv.Close()
	localClient := localSrv.Client()

	var localState wire.State
	apiJson(t, localClient, localSrv.URL, "", http.MethodGet, "/api/state", nil, http.StatusOK, &localState)

	var stores wire.StoreListResult
	apiJson(t, localClient, localSrv.URL, localState.Csrf, http.MethodGet, "/api/store/stores", nil, http.StatusOK, &stores)
	if stores.DefStore != storeindex.DefStoreId || len(stores.Stores) != 1 {
		t.Fatalf("unexpected stores: %+v", stores)
	}

	var page wire.StoreCatalogPage
	apiJson(t, localClient, localSrv.URL, localState.Csrf, http.MethodGet, "/api/store/catalog?q=st", nil, http.StatusOK, &page)
	if page.Total != 1 || page.Items[0].BundleId != "com.example.storeapp" {
		t.Fatalf("unexpected local store catalog: %+v", page)
	}

	apiJson(t, localClient, localSrv.URL, localState.Csrf, http.MethodPut, "/api/table-settings/store", wire.StoreView{Sort: "releasedAt", Direction: wire.Descending}, http.StatusOK, nil)
	apiJson(t, localClient, localSrv.URL, localState.Csrf, http.MethodPost, "/api/store/downloads", wire.StoreDownloadRequest{
		Selection: wire.Selection{Ids: []string{"com.example.storeapp"}},
	}, http.StatusAccepted, nil)

	var pkgId string
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		var libPage wire.LibraryPage
		apiJson(t, localClient, localSrv.URL, localState.Csrf, http.MethodGet, "/api/library", nil, http.StatusOK, &libPage)
		if len(libPage.Items) == 1 && libPage.Items[0].Status == wire.Done {
			pkgId = libPage.Items[0].Id
			break
		}
		time.Sleep(20 * time.Millisecond)
	}
	if pkgId == "" {
		t.Fatal("store download did not complete in local mode")
	}
	var details wire.PackageDetails
	apiJson(t, localClient, localSrv.URL, localState.Csrf, http.MethodGet, "/api/library/details/"+pkgId, nil, http.StatusOK, &details)
	if details.Source != wire.PackageSourceStore || details.SourceStore != storeindex.DefStoreId {
		t.Fatalf("expected store source in details, got %+v", details)
	}

	// 2. Public mode: anonymous request rejected; service account allowed.
	pubDir := t.TempDir()
	if err := os.MkdirAll(filepath.Join(pubDir, "packages"), 0o700); err != nil {
		t.Fatal(err)
	}
	pubApp, err := newTestServer(server.Config{
		DataDir: pubDir,
		Public:  true,
		StoreSources: []storeclient.StoreConfig{{
			Id:       storeindex.DefStoreId,
			Name:     storeindex.DefStoreName,
			IndexUrl: upstream.URL + "/index.v2.zip",
		}},
		StoreHttpClient: upstream.Client(),
	})
	if err != nil {
		t.Fatal(err)
	}
	defer pubApp.Close()

	pubSrv := httptest.NewServer(pubApp.Handler())
	defer pubSrv.Close()
	jar, _ := cookiejar.New(nil)
	pubClient := &http.Client{Jar: jar}

	var pubState wire.State
	apiJson(t, pubClient, pubSrv.URL, "", http.MethodGet, "/api/state", nil, http.StatusOK, &pubState)
	apiJson(t, pubClient, pubSrv.URL, pubState.Csrf, http.MethodGet, "/api/store/catalog", nil, http.StatusUnauthorized, nil)

	// Sign in as service account.
	apiJson(t, pubClient, pubSrv.URL, pubState.Csrf, http.MethodPost, "/api/login", wire.LoginRequest{
		Email:    session.ServiceLogin,
		Password: pubApp.ServicePassword(),
	}, http.StatusOK, nil)
	apiJson(t, pubClient, pubSrv.URL, pubState.Csrf, http.MethodGet, "/api/store/catalog", nil, http.StatusOK, &page)
	if page.Total != 1 {
		t.Fatalf("service account could not read store catalog: %+v", page)
	}
}

func buildLegacyStoreFixtureIpa(t *testing.T, bundle, name, version, build string) ([]byte, string) {
	t.Helper()
	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	plist := `<plist><dict><key>CFBundleIdentifier</key><string>` + bundle + `</string><key>CFBundleDisplayName</key><string>` + name + `</string><key>CFBundleVersion</key><string>` + build + `</string><key>CFBundleShortVersionString</key><string>` + version + `</string><key>MinimumOSVersion</key><string>15.0</string><key>CFBundleExecutable</key><string>App</string></dict></plist>`
	w, err := zw.CreateHeader(&zip.FileHeader{Name: "Payload/App.app/Info.plist", Method: zip.Store})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := w.Write([]byte(plist)); err != nil {
		t.Fatal(err)
	}
	macho := make([]byte, 32)
	binary.LittleEndian.PutUint32(macho[0:4], 0xfeedfacf)
	binary.LittleEndian.PutUint32(macho[4:8], 0x0100000c)
	binary.LittleEndian.PutUint32(macho[12:16], 2)
	ew, err := zw.CreateHeader(&zip.FileHeader{Name: "Payload/App.app/App", Method: zip.Store})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := ew.Write(macho); err != nil {
		t.Fatal(err)
	}
	if err := zw.Close(); err != nil {
		t.Fatal(err)
	}
	raw := buf.Bytes()
	tmp := filepath.Join(t.TempDir(), "legacy-store.ipa")
	if err := os.WriteFile(tmp, raw, 0o600); err != nil {
		t.Fatal(err)
	}
	needsNorm, err := ipa.NeedsZipNormalization(tmp)
	if err != nil || !needsNorm {
		t.Fatalf("expected legacy store fixture to require normalization, got (%v, %v)", needsNorm, err)
	}
	sum := sha256.Sum256(raw)
	return raw, hex.EncodeToString(sum[:])
}

func TestStoreDownloadNormalizesLegacyZip(t *testing.T) {
	ipaBytes, ipaSha := buildLegacyStoreFixtureIpa(t, "com.example.storeapp", "Store App", "1.5", "15")
	upstream := startStoreUpstream(t, ipaBytes, ipaSha)

	localDir := t.TempDir()
	if err := os.MkdirAll(filepath.Join(localDir, "packages"), 0o700); err != nil {
		t.Fatal(err)
	}
	localApp, err := newTestServer(server.Config{
		DataDir: localDir,
		StoreSources: []storeclient.StoreConfig{{
			Id:       storeindex.DefStoreId,
			Name:     storeindex.DefStoreName,
			IndexUrl: upstream.URL + "/index.v2.zip",
		}},
		StoreHttpClient: upstream.Client(),
	})
	if err != nil {
		t.Fatal(err)
	}
	defer localApp.Close()

	localSrv := httptest.NewServer(localApp.Handler())
	defer localSrv.Close()
	localClient := localSrv.Client()

	var localState wire.State
	apiJson(t, localClient, localSrv.URL, "", http.MethodGet, "/api/state", nil, http.StatusOK, &localState)

	apiJson(t, localClient, localSrv.URL, localState.Csrf, http.MethodPost, "/api/store/downloads", wire.StoreDownloadRequest{
		Selection: wire.Selection{Ids: []string{"com.example.storeapp"}},
	}, http.StatusAccepted, nil)

	var doneItem wire.LibraryItem
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		var libPage wire.LibraryPage
		apiJson(t, localClient, localSrv.URL, localState.Csrf, http.MethodGet, "/api/library", nil, http.StatusOK, &libPage)
		if len(libPage.Items) == 1 && libPage.Items[0].Status == wire.Done {
			doneItem = libPage.Items[0]
			break
		}
		time.Sleep(20 * time.Millisecond)
	}
	if doneItem.Id == "" {
		t.Fatal("store download did not complete")
	}

	pkgPath := filepath.Join(localDir, "packages", doneItem.Id+".ipa")
	needsNorm, err := ipa.NeedsZipNormalization(pkgPath)
	if err != nil || needsNorm {
		t.Fatalf("published store package NeedsZipNormalization = (%v, %v), want (false, nil)", needsNorm, err)
	}
	stat, err := os.Stat(pkgPath)
	if err != nil {
		t.Fatal(err)
	}
	if doneItem.Size != stat.Size() {
		t.Fatalf("library entry Size = %d, want normalized file size %d", doneItem.Size, stat.Size())
	}
}

func TestStoreDownloadPublicIsolatedAccountsAllowSameApp(t *testing.T) {
	ipaBytes, ipaSha := buildStoreFixtureIpa(t, "com.example.storeapp", "Store App", "1.5", "15")
	upstream := startStoreUpstream(t, ipaBytes, ipaSha)

	launchPublicStoreServer := func(t *testing.T, shared bool) (*httptest.Server, string) {
		t.Helper()
		dir := t.TempDir()
		if err := os.MkdirAll(filepath.Join(dir, "packages"), 0o700); err != nil {
			t.Fatal(err)
		}
		app, err := newTestServer(server.Config{
			DataDir:       dir,
			Public:        true,
			SharedLibrary: shared,
			Apple: &testApple{
				signIn: func(_ context.Context, login, password, code string) (account.Session, error) {
					return &fakeApple{owner: strings.Split(login, "@")[0]}, nil
				},
				open: func(record db.Identity) (account.Session, error) {
					return &fakeApple{owner: record.Owner}, nil
				},
			},
			StoreSources: []storeclient.StoreConfig{{
				Id:       storeindex.DefStoreId,
				Name:     storeindex.DefStoreName,
				IndexUrl: upstream.URL + "/index.v2.zip",
			}},
			StoreHttpClient: upstream.Client(),
		})
		if err != nil {
			t.Fatal(err)
		}
		ts := httptest.NewTLSServer(app.Handler())
		t.Cleanup(func() { ts.Close(); app.Close() })
		return ts, dir
	}

	waitDone := func(t *testing.T, b *browser) wire.LibraryItem {
		t.Helper()
		deadline := time.Now().Add(5 * time.Second)
		for time.Now().Before(deadline) {
			var libPage wire.LibraryPage
			b.request(http.MethodGet, "/api/library", nil, http.StatusOK, &libPage)
			if len(libPage.Items) == 1 {
				switch libPage.Items[0].Status {
				case wire.Done:
					return libPage.Items[0]
				case wire.Failed, wire.Canceled:
					t.Fatalf("store download ended with status %s (error=%q)", libPage.Items[0].Status, libPage.Items[0].Error)
				}
			}
			time.Sleep(20 * time.Millisecond)
		}
		t.Fatal("store download did not complete")
		return wire.LibraryItem{}
	}

	t.Run("isolated accounts", func(t *testing.T) {
		ts, dir := launchPublicStoreServer(t, false)
		alice := newBrowser(t, ts)
		alice.login("alice@example.test", "pw")
		bob := newBrowser(t, ts)
		bob.login("bob@example.test", "pw")

		alice.request(http.MethodPost, "/api/store/downloads", wire.StoreDownloadRequest{
			Selection: wire.Selection{Ids: []string{"com.example.storeapp"}},
		}, http.StatusAccepted, nil)
		aliceItem := waitDone(t, alice)

		var bobBefore wire.LibraryPage
		bob.request(http.MethodGet, "/api/library", nil, http.StatusOK, &bobBefore)
		if len(bobBefore.Items) != 0 {
			t.Fatalf("expected isolated library for bob before download, got %+v", bobBefore.Items)
		}

		bob.request(http.MethodPost, "/api/store/downloads", wire.StoreDownloadRequest{
			Selection: wire.Selection{Ids: []string{"com.example.storeapp"}},
		}, http.StatusAccepted, nil)
		bobItem := waitDone(t, bob)

		if aliceItem.Id == bobItem.Id {
			t.Fatalf("expected distinct package IDs for isolated accounts, both %q", aliceItem.Id)
		}
		for _, id := range []string{aliceItem.Id, bobItem.Id} {
			if _, err := os.Stat(filepath.Join(dir, "packages", id+".ipa")); err != nil {
				t.Fatalf("missing published package %s: %v", id, err)
			}
		}
	})

	t.Run("shared library", func(t *testing.T) {
		ts, _ := launchPublicStoreServer(t, true)
		alice := newBrowser(t, ts)
		alice.login("alice@example.test", "pw")
		bob := newBrowser(t, ts)
		bob.login("bob@example.test", "pw")

		alice.request(http.MethodPost, "/api/store/downloads", wire.StoreDownloadRequest{
			Selection: wire.Selection{Ids: []string{"com.example.storeapp"}},
		}, http.StatusAccepted, nil)
		aliceItem := waitDone(t, alice)

		var bobLib wire.LibraryPage
		bob.request(http.MethodGet, "/api/library?mine=false", nil, http.StatusOK, &bobLib)
		if len(bobLib.Items) != 1 || bobLib.Items[0].Id != aliceItem.Id {
			t.Fatalf("expected shared library to expose alice's package %q to bob, got %+v", aliceItem.Id, bobLib.Items)
		}

		var versions wire.StoreVersionsResult
		bob.request(http.MethodPost, "/api/store/versions", wire.StoreVersionsRequest{
			Ids: []string{"com.example.storeapp"},
		}, http.StatusOK, &versions)
		if len(versions.Apps) != 1 || len(versions.Apps[0].Versions) != 1 || !versions.Apps[0].Versions[0].InLibrary {
			t.Fatalf("expected InLibrary=true in shared library mode, got %+v", versions)
		}

		bob.request(http.MethodPost, "/api/store/downloads", wire.StoreDownloadRequest{
			Selection: wire.Selection{Ids: []string{"com.example.storeapp"}},
		}, http.StatusAccepted, nil)
		time.Sleep(100 * time.Millisecond)

		var bobAfter wire.LibraryPage
		bob.request(http.MethodGet, "/api/library?mine=false", nil, http.StatusOK, &bobAfter)
		if len(bobAfter.Items) != 1 || bobAfter.Items[0].Id != aliceItem.Id {
			t.Fatalf("expected no duplicate package in shared library mode, got %+v", bobAfter.Items)
		}
	})
}
