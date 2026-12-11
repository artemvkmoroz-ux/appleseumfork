package storeindex

import (
	"archive/zip"
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"image"
	"image/color"
	"image/png"
	"slices"
	"strings"
	"testing"
	"time"
)

func TestEncodeDecodeV2RoundTripAndInvariants(t *testing.T) {
	iconA, pngA := makeTestIcon(t, color.NRGBA{R: 0x10, G: 0x80, B: 0xf0, A: 0xff})
	iconB, pngB := makeTestIcon(t, color.NRGBA{R: 0xe0, G: 0x30, B: 0x40, A: 0xff})
	iconProd, pngProd := makeTestIcon(t, color.NRGBA{R: 0x20, G: 0xc0, B: 0x50, A: 0xff})

	prodId := NewProductId()
	tagId := NewTagId()

	idx := Index{
		Version: FormatVersion,
		Store: StoreMeta{
			Id:          DefStoreId,
			Name:        DefStoreName,
			Description: DefStoreDescription,
			Homepage:    DefStoreHomepage,
			FilesUrl:    DefStoreFilesUrl,
		},
		ReleaseId:   "2026-12-09-001",
		IconsSha256: repeatHex("fe", sha256HexLen),
		Categories: []Category{
			{
				Id:      "finance",
				Name:    LocalizedText{"en": "Banks & Finance", "ru": "Банки и финансы"},
				Aliases: []string{"Banks"},
			},
		},
		Tags: []Tag{
			{
				Id:      tagId,
				Name:    LocalizedText{"en": "Unlimited", "ru": "Безлимит"},
				Aliases: []string{"Unlimited"},
				Color:   TagColorAmber,
				Weight:  50,
			},
		},
		Products: []Product{
			{
				Id:         prodId,
				Name:       "Alpha Bank",
				Aliases:    []string{"АБ", "Alpha"},
				Icon:       iconProd,
				Country:    "RU",
				Categories: []string{"finance"},
				Tags:       []string{tagId},
			},
		},
		Bundles: []Bundle{
			{
				Id:            "ru.alpha.clone",
				ProductId:     prodId,
				AppStoreId:    647_812_345,
				Name:          "Alpha Clone",
				Aliases:       []string{"Alpha Clone Alt"},
				DeveloperName: "Clone LLC",
				DeveloperId:   9_999,
				Icon:          iconB,
				Country:       "ru",
				Categories:    []string{"finance"},
				Tags:          []string{tagId},
				Versions: []Version{
					{
						Version: "15.2.0",
						Build:   "1502",
						MinOs:   "15.0",
						CdHash:  repeatHex("aa", cdHashHexLen),
						File: AssetFile{
							Path:   "2026-12-09-001/ru.alpha.clone-15.2.0-1502-bbbbbbbb.ipa",
							Size:   12_345_678,
							Sha256: repeatHex("bb", sha256HexLen),
						},
					},
					{
						Version:    "15.10.0",
						Build:      "1510",
						MinOs:      "15.0",
						ReleasedAt: "2026-12-08T10:00:00+03:00",
						CdHash:     repeatHex("cc", cdHashHexLen),
						File: AssetFile{
							Path:   "2026-12-09-001/ru.alpha.clone-15.10.0-1510-dddddddd.ipa",
							Size:   12_345_999,
							Sha256: repeatHex("dd", sha256HexLen),
						},
					},
				},
			},
			{
				Id:   "com.example.alpha",
				Name: "Alpha App",
				Icon: iconA,
				Versions: []Version{
					{
						Version: "1.10",
						Build:   "0123",
						MinOs:   "15.0",
						CdHash:  repeatHex("11", cdHashHexLen),
						File: AssetFile{
							Path:   "2026-12-09-001/com.example.alpha-1.10-0123-22222222.ipa",
							Size:   84_934_656,
							Sha256: repeatHex("22", sha256HexLen),
						},
					},
				},
			},
		},
	}

	iconsZip, iconsFile, err := BuildIconsZip(
		map[string][]byte{
			iconA:    pngA,
			iconB:    pngB,
			iconProd: pngProd,
		},
		ReferencedIcons(idx),
	)
	if err != nil {
		t.Fatal(err)
	}
	idx.IconsSha256 = iconsFile.Sha256

	zip1, yaml1, err := BuildIndexZip(idx)
	if err != nil {
		t.Fatal(err)
	}
	zip2, yaml2, err := BuildIndexZip(idx)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(yaml1, yaml2) {
		t.Fatal("EncodeYaml is not byte-deterministic")
	}
	if !bytes.Equal(zip1, zip2) {
		t.Fatal("BuildIndexZip is not byte-deterministic")
	}

	yamlText := string(yaml1)
	for _, want := range []string{
		"version: 2",
		`iconsSha256: "`,
		`version: "1.10"`,
		`build: "0123"`,
		`minOs: "15.0"`,
		"  - id: \"finance\"\n    name:\n      en: \"Banks & Finance\"\n      ru: \"Банки и финансы\"\n    aliases: [\"Banks\"]",
		`developerName: "Clone LLC"`,
		"developerId: 9999",
		"appStoreId: 647812345",
		`releasedAt: "2026-12-08T07:00:00Z"`,
	} {
		if !strings.Contains(yamlText, want) {
			t.Fatalf("expected %q in YAML:\n%s", want, yamlText)
		}
	}

	decoded, rawYaml, err := ReadIndexZipRaw(zip1)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(rawYaml, yaml1) {
		t.Fatalf("expected raw YAML match")
	}
	if decoded.Bundles[0].Id != "com.example.alpha" || decoded.Bundles[1].Id != "ru.alpha.clone" {
		t.Fatalf("bundles not sorted by id: %+v", decoded.Bundles)
	}
	if decoded.Products[0].Country != "ru" || decoded.Bundles[1].Country != "ru" {
		t.Fatalf("expected lowercase country normalization, got prod=%q bundle=%q", decoded.Products[0].Country, decoded.Bundles[1].Country)
	}
	if _, foundIdx, ok := FindBundle(decoded, "ru.alpha.clone"); !ok || foundIdx != 1 {
		t.Fatalf("FindBundle failed: ok=%v idx=%d", ok, foundIdx)
	}

	unpackedIcons, err := ReadIconsZip(iconsZip)
	if err != nil {
		t.Fatal(err)
	}
	if len(unpackedIcons) != 3 || !bytes.Equal(unpackedIcons[iconProd], pngProd) {
		t.Fatalf("icons.zip round-trip mismatch: len=%d", len(unpackedIcons))
	}
}

func TestProjectV1ProjectionAndV2ForwardCompat(t *testing.T) {
	iconB, _ := makeTestIcon(t, color.NRGBA{R: 0xe0, G: 0x30, B: 0x40, A: 0xff})
	prodId := NewProductId()
	badgeTagId := NewTagId()

	idx := Index{
		Version:     FormatVersion,
		Store:       StoreMeta{Id: DefStoreId, Name: DefStoreName, FilesUrl: DefStoreFilesUrl},
		ReleaseId:   "2026-12-09-001",
		IconsSha256: repeatHex("ab", sha256HexLen),
		Categories:  []Category{{Id: "banks", Name: LocalizedText{"en": "Banks", "ru": "Банки"}}},
		Tags: []Tag{
			{Id: badgeTagId, Name: LocalizedText{"en": "Featured"}, Color: TagColorPurple, Weight: 99, Aliases: []string{"Feat"}},
		},
		Products: []Product{
			{Id: prodId, Name: "Т-Банк", Aliases: []string{"Тинькофф"}, Country: "ru", Categories: []string{"banks"}, Tags: []string{badgeTagId}},
		},
		Bundles: []Bundle{
			{
				Id:            "com.tinkoff.clone",
				ProductId:     prodId,
				AppStoreId:    123_456,
				Name:          "Clone App",
				DeveloperName: "Clone Dev",
				DeveloperId:   777,
				Icon:          iconB,
				Country:       "ru",
				Categories:    []string{"banks"},
				Tags:          []string{badgeTagId},
				Versions: []Version{
					{
						Version: "1.0",
						Build:   "10",
						CdHash:  repeatHex("11", cdHashHexLen),
						File: AssetFile{
							Path:   "2026-12-09-001/com.tinkoff.clone-1.0-10-11111111.ipa",
							Size:   1_024,
							Sha256: repeatHex("22", sha256HexLen),
						},
					},
				},
			},
		},
	}

	legacyZip, legacyYaml, err := BuildLegacyIndexZip(idx, 4_096)
	if err != nil {
		t.Fatal(err)
	}
	legacyText := string(legacyYaml)
	if !strings.Contains(legacyText, "version: 1") || !strings.Contains(legacyText, `path: "2026-12-09-001/icons.zip"`) {
		t.Fatalf("unexpected v1 YAML header:\n%s", legacyText)
	}
	if !strings.Contains(legacyText, `name: "Т-Банк"`) || strings.Contains(legacyText, "Featured") || strings.Contains(legacyText, "categories:") || strings.Contains(legacyText, "country:") || strings.Contains(legacyText, "color:") {
		t.Fatalf("v1 projection must include only products->tags without color/categories/country/v2-tags:\n%s", legacyText)
	}

	// Legacy v1 archive is written as index.yaml for old clients, and rejected by v2 readers.
	zr, err := zip.NewReader(bytes.NewReader(legacyZip), int64(len(legacyZip)))
	if err != nil || len(zr.File) != 1 || zr.File[0].Name != LegacyIndexFilename {
		t.Fatalf("expected single %s entry in legacy zip, err=%v", LegacyIndexFilename, err)
	}
	if _, err := ReadIndexZip(legacyZip); err == nil {
		t.Fatalf("expected ReadIndexZip to reject legacy v1 archive")
	}
	if _, err := DecodeYaml(legacyYaml); !errors.Is(err, ErrLegacyFormatVersion) {
		t.Fatalf("expected ErrLegacyFormatVersion for legacy v1 YAML, got %v", err)
	}

	v2Yaml, err := EncodeYaml(idx)
	if err != nil {
		t.Fatal(err)
	}
	// Future version 3 returns ErrUnsupportedVersion.
	rawV3 := bytes.Replace(v2Yaml, []byte("version: 2"), []byte("version: 3"), 1)
	if _, err := DecodeYaml(rawV3); !errors.Is(err, ErrUnsupportedVersion) {
		t.Fatalf("expected ErrUnsupportedVersion for version 3, got %v", err)
	}

	// Unknown optional fields in v2 YAML are ignored cleanly for forward compatibility.
	rawWithFuture := bytes.Replace(v2Yaml, []byte(`build: "10"`), []byte("build: \"10\"\n        futureField: true"), 1)
	decodedFuture, err := DecodeYaml(rawWithFuture)
	if err != nil {
		t.Fatal(err)
	}
	if decodedFuture.Bundles[0].DeveloperName != "Clone Dev" {
		t.Fatalf("unexpected decoded v2 index with futureField: %+v", decodedFuture)
	}
}

func TestVersionsSortedByReleasedAtDescThenNatural(t *testing.T) {
	idx := Index{
		Version:   FormatVersion,
		Store:     StoreMeta{Id: DefStoreId, Name: DefStoreName, FilesUrl: DefStoreFilesUrl},
		ReleaseId: "2026-12-09-001",
		Bundles: []Bundle{
			{
				Id:   "com.example.mimic",
				Name: "Mimic",
				Versions: []Version{
					// Higher version number, older release date -> should sort AFTER newest releasedAt.
					{
						Version:    "9.0.0",
						Build:      "900",
						ReleasedAt: "2026-12-01T10:00:00Z",
						CdHash:     repeatHex("a1", cdHashHexLen),
						File:       AssetFile{Path: "2026-12-09-001/a.ipa", Size: 100, Sha256: repeatHex("b1", sha256HexLen)},
					},
					// Empty releasedAt -> always after dated versions.
					{
						Version: "12.0.0",
						Build:   "1200",
						CdHash:  repeatHex("a3", cdHashHexLen),
						File:    AssetFile{Path: "2026-12-09-001/c.ipa", Size: 100, Sha256: repeatHex("b3", sha256HexLen)},
					},
					// Newer mimicry with lower semver -> MUST be first.
					{
						Version:    "2.18.1",
						Build:      "2181",
						ReleasedAt: "2026-12-08T10:00:00Z",
						CdHash:     repeatHex("a2", cdHashHexLen),
						File:       AssetFile{Path: "2026-12-09-001/b.ipa", Size: 100, Sha256: repeatHex("b2", sha256HexLen)},
					},
				},
			},
		},
	}

	Canonicalize(&idx)
	vers := idx.Bundles[0].Versions
	if vers[0].Version != "2.18.1" || vers[1].Version != "9.0.0" || vers[2].Version != "12.0.0" {
		t.Fatalf("unexpected version sort order: %+v", vers)
	}
}

func TestV2OpsCategoriesProductsTagsBundlesAndReleaseNotes(t *testing.T) {
	now := time.Date(2_026, time.December, 9, 15, 0, 0, 0, time.UTC)
	if got := NextReleaseId(now, nil); got != "2026-12-09-001" {
		t.Fatalf("NextReleaseId empty = %q", got)
	}
	if got := NextReleaseId(now, []string{"2026-12-08-004", "2026-12-09-001", "2026-12-09-003"}); got != "2026-12-09-004" {
		t.Fatalf("NextReleaseId seq = %q", got)
	}
	if !ValidCategoryId("social-networks") || ValidCategoryId("-bad") || ValidCategoryId("Bad") {
		t.Fatal("unexpected ValidCategoryId behavior")
	}
	if !ValidCountryCode("ru") || ValidCountryCode("RU") || ValidCountryCode("rus") {
		t.Fatal("unexpected ValidCountryCode behavior")
	}

	iconNew, _ := makeTestIcon(t, color.NRGBA{R: 0x01, G: 0x02, B: 0x03, A: 0xff})
	iconOld, _ := makeTestIcon(t, color.NRGBA{R: 0x10, G: 0x20, B: 0x30, A: 0xff})

	idx := Index{
		Version:   FormatVersion,
		Store:     StoreMeta{Id: DefStoreId, Name: DefStoreName, FilesUrl: DefStoreFilesUrl},
		ReleaseId: "2026-12-08-001",
		Bundles:   []Bundle{},
	}

	vOld := Version{
		Version:    "1.0",
		Build:      "10",
		ReleasedAt: "2026-12-01T00:00:00Z",
		CdHash:     repeatHex("a1", cdHashHexLen),
		File:       AssetFile{Path: "2026-12-01-001/com.example.app-1.0-10-11111111.ipa", Size: 1_000, Sha256: repeatHex("11", sha256HexLen)},
	}
	vNew := Version{
		Version:    "2.0",
		Build:      "20",
		ReleasedAt: "2026-12-05T00:00:00Z",
		CdHash:     repeatHex("a2", cdHashHexLen),
		File:       AssetFile{Path: "2026-12-08-001/com.example.app-2.0-20-22222222.ipa", Size: 2_000, Sha256: repeatHex("22", sha256HexLen)},
	}

	UpsertVersion(&idx, Bundle{Id: "com.example.app", Name: "New Name", AppStoreId: 200, DeveloperName: "New Dev", Icon: iconNew}, vNew)
	UpsertVersion(&idx, Bundle{Id: "com.example.app", Name: "Old Name", AppStoreId: 100, Icon: iconOld}, vOld)
	if idx.Bundles[0].Name != "New Name" || idx.Bundles[0].Icon != iconNew || idx.Bundles[0].Versions[0].Version != "2.0" {
		t.Fatalf("unexpected UpsertVersion state: %+v", idx.Bundles[0])
	}

	RetagDraft(&idx, "2026-12-08-001", "2026-12-09-001")
	if idx.ReleaseId != "2026-12-09-001" || idx.Bundles[0].Versions[0].File.Path != "2026-12-09-001/com.example.app-2.0-20-22222222.ipa" {
		t.Fatalf("RetagDraft failed: %+v", idx)
	}
	if idx.Bundles[0].Versions[1].File.Path != "2026-12-01-001/com.example.app-1.0-10-11111111.ipa" {
		t.Fatalf("RetagDraft modified historical version path: %s", idx.Bundles[0].Versions[1].File.Path)
	}

	// Category create + slug rename + membership sync + delete cleanup.
	if _, err := SaveCategory(&idx, "", "finance", LocalizedText{"en": "Finance", "ru": "Финансы"}, []string{"Money"}, nil, nil); err != nil {
		t.Fatal(err)
	}
	tag1, err := SaveTag(&idx, "", LocalizedText{"en": "Russian", "ru": "Русский"}, nil, TagColorBlue, 10, nil, []string{"com.example.app"})
	if err != nil {
		t.Fatal(err)
	}
	prod1, err := SaveProduct(&idx, "", "Example Product", []string{"ExProd"}, iconNew, "RU", []string{"finance"}, []string{tag1.Id}, []string{"com.example.app"})
	if err != nil {
		t.Fatal(err)
	}
	if b, _, _ := FindBundle(idx, "com.example.app"); b.ProductId != prod1.Id {
		t.Fatalf("expected SaveProduct to link bundle, got %q", b.ProductId)
	}
	if _, err := SaveCategory(&idx, "finance", "banks", LocalizedText{"en": "Banks", "ru": "Банки"}, nil, nil, nil); err != nil {
		t.Fatal(err)
	}
	if p, _, _ := FindProduct(idx, prod1.Id); !slices.Equal(p.Categories, []string{"banks"}) {
		t.Fatalf("expected SaveCategory rename to update product ref, got %v", p.Categories)
	}
	if _, err := SaveCategory(&idx, "banks", "banks", LocalizedText{"en": "Banks", "ru": "Банки"}, nil, []string{}, []string{"com.example.app"}); err != nil {
		t.Fatal(err)
	}
	if p, _, _ := FindProduct(idx, prod1.Id); len(p.Categories) != 0 {
		t.Fatalf("expected SaveCategory membership sync to detach product, got %v", p.Categories)
	}
	if b, _, _ := FindBundle(idx, "com.example.app"); !slices.Equal(b.Categories, []string{"banks"}) {
		t.Fatalf("expected SaveCategory membership sync to attach bundle, got %v", b.Categories)
	}
	if err := UpdateBundleMeta(&idx, "com.example.app", prod1.Id, "Renamed Bundle", "KZ", []string{"banks"}, []string{tag1.Id}, []string{"Alias"}); err != nil {
		t.Fatal(err)
	}
	if b, _, _ := FindBundle(idx, "com.example.app"); b.Country != "kz" || b.Name != "Renamed Bundle" {
		t.Fatalf("unexpected UpdateBundleMeta result: %+v", b)
	}

	diff := ComputeDiff(nil, idx)
	notes := FormatReleaseNotes(idx, nil, diff)
	for _, want := range []string{
		"Release `2026-12-09-001` — 1 bundle (2 versions total).",
		"### Bundles added — 1 bundle (2 versions)",
		"[Example Product, Russian]: `com.example.app`",
		"### Products added — 1 product",
		"### Categories added — 1 category",
		"### Tags added — 1 tag",
	} {
		if !strings.Contains(notes, want) {
			t.Fatalf("missing %q in notes:\n%s", want, notes)
		}
	}

	if _, err := DeleteCategory(&idx, "banks"); err != nil {
		t.Fatal(err)
	}
	if _, err := DeleteTag(&idx, tag1.Id); err != nil {
		t.Fatal(err)
	}
	if _, err := DeleteProduct(&idx, prod1.Id); err != nil {
		t.Fatal(err)
	}
	if b, _, _ := FindBundle(idx, "com.example.app"); b.ProductId != "" || len(b.Categories) != 0 || len(b.Tags) != 0 {
		t.Fatalf("expected delete cascades to clear refs on bundle, got %+v", b)
	}
	if _, ok := RemoveVersion(&idx, "com.example.app", vNew.CdHash, func(v Version) *Bundle {
		return &Bundle{Name: "Old Name", AppStoreId: 100}
	}); !ok {
		t.Fatal("RemoveVersion failed")
	}
	if b, _, _ := FindBundle(idx, "com.example.app"); b.Name != "Old Name" || b.AppStoreId != 100 {
		t.Fatalf("expected metadata refreshed from remaining version, got %+v", b)
	}
	if removed, ok := DeleteBundle(&idx, "com.example.app"); !ok || removed.Id != "com.example.app" || len(idx.Bundles) != 0 {
		t.Fatalf("expected DeleteBundle to remove bundle, ok=%v removed=%+v remaining=%d", ok, removed, len(idx.Bundles))
	}
	if _, ok := DeleteBundle(&idx, "com.example.app"); ok {
		t.Fatal("expected DeleteBundle on missing bundle to return false")
	}
}

func makeTestIcon(t *testing.T, fill color.NRGBA) (string, []byte) {
	t.Helper()
	img := image.NewNRGBA(image.Rect(0, 0, 16, 16))
	for y := range 16 {
		for x := range 16 {
			img.SetNRGBA(x, y, fill)
		}
	}
	var buf bytes.Buffer
	if err := png.Encode(&buf, img); err != nil {
		t.Fatal(err)
	}
	name, out, err := NormalizeIcon(buf.Bytes())
	if err != nil {
		t.Fatal(err)
	}
	sum := sha256.Sum256(out)
	if name != hex.EncodeToString(sum[:])[:iconHashHexLen]+".png" {
		t.Fatalf("unexpected normalized icon name %q", name)
	}
	return name, out
}

func repeatHex(chunk string, totalLen int) string {
	return strings.Repeat(chunk, totalLen/len(chunk))
}
