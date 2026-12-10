package storeindex

import (
	"fmt"
	"slices"
	"strconv"
	"strings"
	"time"
)

// FindBundle locates bundleId in a sorted idx.Bundles slice using binary search.
func FindBundle(idx Index, bundleId string) (Bundle, int, bool) {
	pos, found := slices.BinarySearchFunc(idx.Bundles, bundleId, func(b Bundle, target string) int {
		return strings.Compare(b.Id, target)
	})
	if !found {
		return Bundle{}, -1, false
	}
	return idx.Bundles[pos], pos, true
}

func findById[T any](items []T, id string, getId func(T) string) (T, int, bool) {
	if id == "" {
		var zero T
		return zero, -1, false
	}
	for i, item := range items {
		if getId(item) == id {
			return item, i, true
		}
	}
	var zero T
	return zero, -1, false
}

// FindCategory locates a category by slug id.
func FindCategory(idx Index, id string) (Category, int, bool) {
	return findById(idx.Categories, strings.ToLower(strings.TrimSpace(id)), func(c Category) string { return c.Id })
}

// FindProduct locates a product by UUID id.
func FindProduct(idx Index, id string) (Product, int, bool) {
	return findById(idx.Products, strings.TrimSpace(id), func(p Product) string { return p.Id })
}

// FindTag locates a public tag by UUID id.
func FindTag(idx Index, id string) (Tag, int, bool) {
	return findById(idx.Tags, strings.TrimSpace(id), func(t Tag) string { return t.Id })
}

// NextReleaseId returns the next YYYY-MM-DD-NNN tag for now.UTC() after publishedTags.
func NextReleaseId(now time.Time, publishedTags []string) string {
	prefix := now.UTC().Format("2006-01-02") + "-"
	maxSeq := 0
	for _, tag := range publishedTags {
		suffix, ok := strings.CutPrefix(tag, prefix)
		if !ok || len(suffix) == 0 {
			continue
		}
		n, err := strconv.Atoi(suffix)
		if err == nil && n > maxSeq {
			maxSeq = n
		}
	}
	return fmt.Sprintf("%s%03d", prefix, maxSeq+1)
}

// CanonicalAssetName returns the GitHub-safe IPA asset name <bundleId>-<version>-<build>-<sha256[:8]>.ipa,
// omitting <build> when it is empty or matches <version>.
func CanonicalAssetName(bundleId, version, build, sha256Hex string) string {
	prefix := sha256Hex
	if len(prefix) > assetHashPrefixLen {
		prefix = prefix[:assetHashPrefixLen]
	}
	bundleSeg := sanitizeAssetSegment(bundleId)
	verSeg := sanitizeAssetSegment(version)
	hashSeg := sanitizeAssetSegment(prefix)
	if strings.TrimSpace(build) == "" {
		return fmt.Sprintf("%s-%s-%s.ipa", bundleSeg, verSeg, hashSeg)
	}
	buildSeg := sanitizeAssetSegment(build)
	if buildSeg == verSeg {
		return fmt.Sprintf("%s-%s-%s.ipa", bundleSeg, verSeg, hashSeg)
	}
	return fmt.Sprintf("%s-%s-%s-%s.ipa", bundleSeg, verSeg, buildSeg, hashSeg)
}

// RetagDraft updates idx.ReleaseId and draft version paths from oldReleaseId to newReleaseId.
func RetagDraft(idx *Index, oldReleaseId, newReleaseId string) {
	if idx == nil || newReleaseId == "" {
		return
	}
	idx.ReleaseId = newReleaseId
	if oldReleaseId == "" || oldReleaseId == newReleaseId {
		return
	}
	oldPrefix := oldReleaseId + "/"
	newPrefix := newReleaseId + "/"
	for i := range idx.Bundles {
		for j := range idx.Bundles[i].Versions {
			if rest, ok := strings.CutPrefix(idx.Bundles[i].Versions[j].File.Path, oldPrefix); ok {
				idx.Bundles[i].Versions[j].File.Path = newPrefix + rest
			}
		}
	}
}

// CheckDuplicate checks whether a candidate build collides with idx by cdHash or (bundleId, version, build).
func CheckDuplicate(idx Index, bundleId, version, build, cdHash string, allowSameVersion bool) error {
	for _, b := range idx.Bundles {
		for _, ver := range b.Versions {
			if ver.CdHash == cdHash {
				return &DuplicateError{
					Kind:     DuplicateCdHash,
					BundleId: b.Id,
					Existing: ver,
				}
			}
		}
	}
	if allowSameVersion {
		return nil
	}
	if b, _, found := FindBundle(idx, bundleId); found {
		for _, ver := range b.Versions {
			if ver.Version == version && ver.Build == build {
				return &DuplicateError{
					Kind:     DuplicateVersion,
					BundleId: bundleId,
					Existing: ver,
				}
			}
		}
	}
	return nil
}

// UpsertVersion inserts ver into idx and keeps bundle-level IPA metadata anchored to the newest version by release date.
func UpsertVersion(idx *Index, bundleMeta Bundle, ver Version) {
	if idx == nil {
		return
	}
	for i := range idx.Bundles {
		if idx.Bundles[i].Id != bundleMeta.Id {
			continue
		}
		b := &idx.Bundles[i]
		b.Versions = append(b.Versions, ver)
		slices.SortFunc(b.Versions, CompareVersionsNewestFirst)
		mergeBundleMetadata(b, bundleMeta, b.Versions[0].CdHash == ver.CdHash)
		Canonicalize(idx)
		return
	}
	bundleMeta.Versions = []Version{ver}
	idx.Bundles = append(idx.Bundles, bundleMeta)
	Canonicalize(idx)
}

// RemoveVersion removes the version identified by (bundleId, cdHash), prunes empty bundles,
// and refreshes bundle-level IPA metadata via metaLookup when the newest version is removed.
func RemoveVersion(idx *Index, bundleId, cdHash string, metaLookup func(Version) *Bundle) (removed Version, ok bool) {
	if idx == nil {
		return Version{}, false
	}
	for i := range idx.Bundles {
		if idx.Bundles[i].Id != bundleId {
			continue
		}
		b := &idx.Bundles[i]
		verIdx := -1
		for j, v := range b.Versions {
			if v.CdHash == cdHash {
				verIdx = j
				removed = v
				break
			}
		}
		if verIdx < 0 {
			return Version{}, false
		}
		b.Versions = slices.Delete(b.Versions, verIdx, verIdx+1)
		if len(b.Versions) == 0 {
			idx.Bundles = slices.Delete(idx.Bundles, i, i+1)
			return removed, true
		}
		if verIdx == 0 && metaLookup != nil {
			if nextMeta := metaLookup(b.Versions[0]); nextMeta != nil {
				mergeBundleMetadata(b, *nextMeta, true)
			}
		}
		return removed, true
	}
	return Version{}, false
}

// DeleteBundle removes the bundle identified by bundleId along with all of its versions.
func DeleteBundle(idx *Index, bundleId string) (Bundle, bool) {
	if idx == nil {
		return Bundle{}, false
	}
	for i := range idx.Bundles {
		if idx.Bundles[i].Id != bundleId {
			continue
		}
		removed := idx.Bundles[i]
		idx.Bundles = slices.Delete(idx.Bundles, i, i+1)
		return removed, true
	}
	return Bundle{}, false
}

// SaveCategory creates or updates a category keyed by slug id, renaming references across products and bundles when prevId changes,
// and optionally syncing attached product and bundle memberships when non-nil slices are provided.
func SaveCategory(idx *Index, prevId, id string, name LocalizedText, aliases, productIds, bundleIds []string) (Category, error) {
	if idx == nil {
		return Category{}, nil
	}
	prevId = strings.ToLower(strings.TrimSpace(prevId))
	id = strings.ToLower(strings.TrimSpace(id))
	normName := NormalizeLocalizedText(name)
	if !ValidCategoryId(id) {
		return Category{}, fmt.Errorf("%w: invalid category id %q", ErrInvalidCategory, id)
	}
	if err := ValidateLocalizedText(normName, "category "+id); err != nil {
		return Category{}, fmt.Errorf("%w: %w", ErrInvalidCategory, err)
	}
	primary := normName.Primary()

	targetIdx := -1
	if prevId != "" {
		_, pos, found := FindCategory(*idx, prevId)
		if !found {
			return Category{}, fmt.Errorf("%w: category %q", ErrNotFound, prevId)
		}
		targetIdx = pos
	}
	for i, existing := range idx.Categories {
		if i == targetIdx {
			continue
		}
		if existing.Id == id {
			return Category{}, fmt.Errorf("%w: category id %q already exists", ErrInvalidCategory, id)
		}
		if existing.Name.Primary() == primary {
			return Category{}, fmt.Errorf("%w: category %q already exists", ErrInvalidCategory, primary)
		}
	}

	var wantProducts, wantBundles map[string]bool
	var err error
	if productIds != nil {
		wantProducts, err = resolveProductIdSet(*idx, productIds)
		if err != nil {
			return Category{}, err
		}
	}
	if bundleIds != nil {
		wantBundles, err = resolveBundleIdSet(*idx, bundleIds)
		if err != nil {
			return Category{}, err
		}
	}

	cat := Category{
		Id:      id,
		Name:    normName,
		Aliases: uniqueNonEmpty(aliases),
	}
	if targetIdx < 0 {
		idx.Categories = append(idx.Categories, cat)
	} else {
		idx.Categories[targetIdx] = cat
		if prevId != id {
			replaceCategoryRef(idx, prevId, id)
		}
	}
	if wantProducts != nil {
		for i := range idx.Products {
			p := &idx.Products[i]
			p.Categories = syncStringMembership(p.Categories, id, wantProducts[p.Id])
		}
	}
	if wantBundles != nil {
		for i := range idx.Bundles {
			b := &idx.Bundles[i]
			b.Categories = syncStringMembership(b.Categories, id, wantBundles[b.Id])
		}
	}

	Canonicalize(idx)
	saved, _, _ := FindCategory(*idx, id)
	return saved, nil
}

// DeleteCategory removes a category and strips its id from every product and bundle.
func DeleteCategory(idx *Index, id string) (Category, error) {
	if idx == nil {
		return Category{}, nil
	}
	id = strings.ToLower(strings.TrimSpace(id))
	removed, pos, found := FindCategory(*idx, id)
	if !found {
		return Category{}, fmt.Errorf("%w: category %q", ErrNotFound, id)
	}
	idx.Categories = slices.Delete(idx.Categories, pos, pos+1)
	for i := range idx.Products {
		idx.Products[i].Categories = removeExactString(idx.Products[i].Categories, removed.Id)
	}
	for i := range idx.Bundles {
		idx.Bundles[i].Categories = removeExactString(idx.Bundles[i].Categories, removed.Id)
	}
	Canonicalize(idx)
	return removed, nil
}

func replaceCategoryRef(idx *Index, oldId, newId string) {
	for i := range idx.Products {
		for j, cid := range idx.Products[i].Categories {
			if cid == oldId {
				idx.Products[i].Categories[j] = newId
			}
		}
	}
	for i := range idx.Bundles {
		for j, cid := range idx.Bundles[i].Categories {
			if cid == oldId {
				idx.Bundles[i].Categories[j] = newId
			}
		}
	}
}

// SaveTag creates or updates a public store tag and syncs its membership across idx.Products and idx.Bundles.
func SaveTag(idx *Index, id string, name LocalizedText, aliases []string, color TagColor, weight int, productIds, bundleIds []string) (Tag, error) {
	if idx == nil {
		return Tag{}, nil
	}
	id = strings.TrimSpace(id)
	normName := NormalizeLocalizedText(name)
	if err := ValidateLocalizedText(normName, "tag"); err != nil {
		return Tag{}, fmt.Errorf("%w: %w", ErrInvalidTag, err)
	}
	primary := normName.Primary()
	if !ValidTagColor(color) {
		return Tag{}, fmt.Errorf("%w: invalid tag color %q", ErrInvalidTag, color)
	}
	if color == "" {
		color = TagColorBlue
	}

	targetIdx := -1
	if id != "" {
		_, pos, found := FindTag(*idx, id)
		if !found {
			return Tag{}, fmt.Errorf("%w: tag %q", ErrNotFound, id)
		}
		targetIdx = pos
	}
	for i, existing := range idx.Tags {
		if i != targetIdx && existing.Name.Primary() == primary {
			return Tag{}, fmt.Errorf("%w: tag %q already exists", ErrInvalidTag, primary)
		}
	}

	wantProducts, err := resolveProductIdSet(*idx, productIds)
	if err != nil {
		return Tag{}, err
	}
	wantBundles, err := resolveBundleIdSet(*idx, bundleIds)
	if err != nil {
		return Tag{}, err
	}

	var savedId string
	if targetIdx < 0 {
		savedId = NewTagId()
		idx.Tags = append(idx.Tags, Tag{
			Id:      savedId,
			Name:    normName,
			Aliases: uniqueNonEmpty(aliases),
			Color:   color,
			Weight:  weight,
		})
	} else {
		tag := &idx.Tags[targetIdx]
		savedId = tag.Id
		tag.Name = normName
		tag.Aliases = uniqueNonEmpty(aliases)
		tag.Color = color
		tag.Weight = weight
	}

	for i := range idx.Products {
		p := &idx.Products[i]
		p.Tags = syncStringMembership(p.Tags, savedId, wantProducts[p.Id])
	}
	for i := range idx.Bundles {
		b := &idx.Bundles[i]
		b.Tags = syncStringMembership(b.Tags, savedId, wantBundles[b.Id])
	}

	Canonicalize(idx)
	saved, _, _ := FindTag(*idx, savedId)
	return saved, nil
}

// DeleteTag removes a public tag from idx.Tags and strips its id from every product and bundle.
func DeleteTag(idx *Index, id string) (Tag, error) {
	if idx == nil {
		return Tag{}, nil
	}
	id = strings.TrimSpace(id)
	removed, pos, found := FindTag(*idx, id)
	if !found {
		return Tag{}, fmt.Errorf("%w: tag %q", ErrNotFound, id)
	}
	idx.Tags = slices.Delete(idx.Tags, pos, pos+1)
	for i := range idx.Products {
		idx.Products[i].Tags = removeExactString(idx.Products[i].Tags, removed.Id)
	}
	for i := range idx.Bundles {
		idx.Bundles[i].Tags = removeExactString(idx.Bundles[i].Tags, removed.Id)
	}
	Canonicalize(idx)
	return removed, nil
}

// SaveProduct creates or updates a store product and syncs Bundle.ProductId membership across idx.Bundles.
func SaveProduct(idx *Index, id, name string, aliases []string, icon, country string, categoryIds, tagIds, bundleIds []string) (Product, error) {
	if idx == nil {
		return Product{}, nil
	}
	id = strings.TrimSpace(id)
	name = strings.TrimSpace(name)
	icon = strings.TrimSpace(icon)
	country = NormalizeCountryCode(country)
	if name == "" {
		return Product{}, fmt.Errorf("%w: product name is required", ErrInvalidProduct)
	}
	if icon != "" && !ValidIconName(icon) {
		return Product{}, fmt.Errorf("%w: invalid icon filename %q", ErrInvalidProduct, icon)
	}
	if country != "" && !ValidCountryCode(country) {
		return Product{}, fmt.Errorf("%w: invalid country code %q", ErrInvalidCountry, country)
	}
	cleanCats, cleanTags, err := validateRefSelection(*idx, categoryIds, tagIds)
	if err != nil {
		return Product{}, err
	}
	wantBundles, err := resolveBundleIdSet(*idx, bundleIds)
	if err != nil {
		return Product{}, err
	}

	targetIdx := -1
	if id != "" {
		_, pos, found := FindProduct(*idx, id)
		if !found {
			return Product{}, fmt.Errorf("%w: product %q", ErrNotFound, id)
		}
		targetIdx = pos
	}

	var savedId string
	if targetIdx < 0 {
		savedId = NewProductId()
		idx.Products = append(idx.Products, Product{
			Id:         savedId,
			Name:       name,
			Aliases:    uniqueNonEmpty(aliases),
			Icon:       icon,
			Country:    country,
			Categories: cleanCats,
			Tags:       cleanTags,
		})
	} else {
		p := &idx.Products[targetIdx]
		savedId = p.Id
		p.Name = name
		p.Aliases = uniqueNonEmpty(aliases)
		p.Icon = icon
		p.Country = country
		p.Categories = cleanCats
		p.Tags = cleanTags
	}

	for i := range idx.Bundles {
		b := &idx.Bundles[i]
		if wantBundles[b.Id] {
			b.ProductId = savedId
		} else if b.ProductId == savedId {
			b.ProductId = ""
		}
	}

	Canonicalize(idx)
	saved, _, _ := FindProduct(*idx, savedId)
	return saved, nil
}

// DeleteProduct removes a product and detaches any bundles previously linked to it.
func DeleteProduct(idx *Index, id string) (Product, error) {
	if idx == nil {
		return Product{}, nil
	}
	id = strings.TrimSpace(id)
	removed, pos, found := FindProduct(*idx, id)
	if !found {
		return Product{}, fmt.Errorf("%w: product %q", ErrNotFound, id)
	}
	idx.Products = slices.Delete(idx.Products, pos, pos+1)
	for i := range idx.Bundles {
		if idx.Bundles[i].ProductId == removed.Id {
			idx.Bundles[i].ProductId = ""
		}
	}
	Canonicalize(idx)
	return removed, nil
}

// UpdateBundleMeta updates a bundle's product link, manual display name, country, categories, tags, and search aliases.
func UpdateBundleMeta(idx *Index, bundleId, productId, name, country string, categoryIds, tagIds, aliases []string) error {
	if idx == nil {
		return nil
	}
	_, pos, found := FindBundle(*idx, bundleId)
	if !found {
		return fmt.Errorf("%w: bundle %q", ErrNotFound, bundleId)
	}
	productId = strings.TrimSpace(productId)
	if productId != "" {
		if _, _, ok := FindProduct(*idx, productId); !ok {
			return fmt.Errorf("%w: %q", ErrInvalidProduct, productId)
		}
	}
	country = NormalizeCountryCode(country)
	if country != "" && !ValidCountryCode(country) {
		return fmt.Errorf("%w: %q", ErrInvalidCountry, country)
	}
	cleanCats, cleanTags, err := validateRefSelection(*idx, categoryIds, tagIds)
	if err != nil {
		return err
	}
	b := &idx.Bundles[pos]
	if trimmedName := strings.TrimSpace(name); trimmedName != "" {
		b.Name = trimmedName
	}
	b.ProductId = productId
	b.Country = country
	b.Categories = cleanCats
	b.Tags = cleanTags
	b.Aliases = uniqueNonEmpty(aliases)
	Canonicalize(idx)
	return nil
}

func resolveIdSet[T any](items []T, ids []string, getId func(T) string, sentinel error) (map[string]bool, error) {
	existing := make(map[string]bool, len(items))
	for _, item := range items {
		existing[getId(item)] = true
	}
	want := make(map[string]bool, len(ids))
	for _, raw := range ids {
		id := strings.TrimSpace(raw)
		if id == "" {
			continue
		}
		if !existing[id] {
			return nil, fmt.Errorf("%w: %q", sentinel, id)
		}
		want[id] = true
	}
	return want, nil
}

func resolveProductIdSet(idx Index, ids []string) (map[string]bool, error) {
	return resolveIdSet(idx.Products, ids, func(p Product) string { return p.Id }, ErrInvalidProduct)
}

func resolveBundleIdSet(idx Index, ids []string) (map[string]bool, error) {
	return resolveIdSet(idx.Bundles, ids, func(b Bundle) string { return b.Id }, ErrNotFound)
}

func validateRefSelection(idx Index, categoryIds, tagIds []string) ([]string, []string, error) {
	catSet := make(map[string]bool, len(idx.Categories))
	for _, cat := range idx.Categories {
		catSet[cat.Id] = true
	}
	tagSet := make(map[string]bool, len(idx.Tags))
	for _, tag := range idx.Tags {
		tagSet[tag.Id] = true
	}
	cleanCats := uniqueNonEmpty(categoryIds)
	for _, cid := range cleanCats {
		if !catSet[cid] {
			return nil, nil, fmt.Errorf("%w: %q", ErrInvalidCategory, cid)
		}
	}
	cleanTags := uniqueNonEmpty(tagIds)
	for _, tid := range cleanTags {
		if !tagSet[tid] {
			return nil, nil, fmt.Errorf("%w: %q", ErrInvalidTag, tid)
		}
	}
	return cleanCats, cleanTags, nil
}

func syncStringMembership(list []string, target string, want bool) []string {
	has := slices.Contains(list, target)
	if want {
		if !has {
			return append(list, target)
		}
		return list
	}
	if has {
		return removeExactString(list, target)
	}
	return list
}

// FormatChecksums formats standard SHA256SUMS lines sorted by filename.
func FormatChecksums(entries map[string]string) []byte {
	names := make([]string, 0, len(entries))
	for name := range entries {
		names = append(names, name)
	}
	slices.Sort(names)

	var b strings.Builder
	for _, name := range names {
		fmt.Fprintf(&b, "%s  %s\n", entries[name], name)
	}
	return []byte(b.String())
}

// ComputeDiff computes the release diff between the last published release index (nil on initial release) and active.
func ComputeDiff(latest *Index, active Index) ReleaseDiff {
	var diff ReleaseDiff
	if latest == nil {
		for _, b := range active.Bundles {
			for _, ver := range b.Versions {
				diff.Added = append(diff.Added, VersionRef{
					BundleId: b.Id,
					Version:  ver.Version,
					Build:    ver.Build,
				})
			}
		}
		for _, cat := range active.Categories {
			diff.CategoriesAdded = append(diff.CategoriesAdded, cat.Name.Primary())
		}
		for _, prod := range active.Products {
			diff.ProductsAdded = append(diff.ProductsAdded, prod.Name)
		}
		for _, tag := range active.Tags {
			diff.TagsAdded = append(diff.TagsAdded, tag.Name.Primary())
		}
		return diff
	}

	latestVersions := make(map[string]bool)
	latestBundles := make(map[string]Bundle, len(latest.Bundles))
	for _, b := range latest.Bundles {
		latestBundles[b.Id] = b
		for _, ver := range b.Versions {
			latestVersions[b.Id+":"+ver.CdHash] = true
		}
	}

	activeVersions := make(map[string]bool)
	for _, b := range active.Bundles {
		for _, ver := range b.Versions {
			key := b.Id + ":" + ver.CdHash
			activeVersions[key] = true
			if !latestVersions[key] {
				diff.Added = append(diff.Added, VersionRef{
					BundleId: b.Id,
					Version:  ver.Version,
					Build:    ver.Build,
				})
			}
		}
		if prev, exists := latestBundles[b.Id]; exists && bundleMetaChanged(prev, b) {
			diff.BundlesUpdated = append(diff.BundlesUpdated, b.Id)
		}
	}

	for _, b := range latest.Bundles {
		for _, ver := range b.Versions {
			if !activeVersions[b.Id+":"+ver.CdHash] {
				diff.Removed = append(diff.Removed, VersionRef{
					BundleId: b.Id,
					Version:  ver.Version,
					Build:    ver.Build,
				})
			}
		}
	}

	diff.CategoriesAdded, diff.CategoriesUpdated, diff.CategoriesRemoved = diffNamedEntities(
		latest.Categories,
		active.Categories,
		func(c Category) string { return c.Id },
		func(c Category) string { return c.Name.Primary() },
		func(a, b Category) bool { return !a.Name.Equal(b.Name) || !slices.Equal(a.Aliases, b.Aliases) },
	)
	diff.ProductsAdded, diff.ProductsUpdated, diff.ProductsRemoved = diffNamedEntities(
		latest.Products,
		active.Products,
		func(p Product) string { return p.Id },
		func(p Product) string { return p.Name },
		productMetaChanged,
	)
	diff.TagsAdded, diff.TagsUpdated, diff.TagsRemoved = diffNamedEntities(
		latest.Tags,
		active.Tags,
		func(t Tag) string { return t.Id },
		func(t Tag) string { return t.Name.Primary() },
		func(a, b Tag) bool {
			return !a.Name.Equal(b.Name) || a.Color != b.Color || a.Weight != b.Weight || !slices.Equal(a.Aliases, b.Aliases)
		},
	)
	return diff
}

func bundleMetaChanged(a, b Bundle) bool {
	return a.ProductId != b.ProductId ||
		a.Name != b.Name ||
		a.Country != b.Country ||
		!slices.Equal(a.Categories, b.Categories) ||
		!slices.Equal(a.Tags, b.Tags) ||
		!slices.Equal(a.Aliases, b.Aliases)
}

func productMetaChanged(a, b Product) bool {
	return a.Name != b.Name ||
		a.Icon != b.Icon ||
		a.Country != b.Country ||
		!slices.Equal(a.Categories, b.Categories) ||
		!slices.Equal(a.Tags, b.Tags) ||
		!slices.Equal(a.Aliases, b.Aliases)
}

func diffNamedEntities[T any](
	prevList, nextList []T,
	getId func(T) string,
	getName func(T) string,
	changed func(T, T) bool,
) (added, updated, removed []string) {
	prevMap := make(map[string]T, len(prevList))
	for _, item := range prevList {
		prevMap[getId(item)] = item
	}
	activeIds := make(map[string]bool, len(nextList))
	for _, item := range nextList {
		id := getId(item)
		activeIds[id] = true
		prev, exists := prevMap[id]
		if !exists {
			added = append(added, getName(item))
		} else if changed(prev, item) {
			updated = append(updated, getName(item))
		}
	}
	for _, item := range prevList {
		if !activeIds[getId(item)] {
			removed = append(removed, getName(item))
		}
	}
	return added, updated, removed
}

// FormatReleaseNotes formats concise technical English release notes for a draft or published release.
func FormatReleaseNotes(idx Index, latest *Index, diff ReleaseDiff) string {
	totalVersions := 0
	tagById := make(map[string]Tag, len(idx.Tags))
	productById := make(map[string]Product, len(idx.Products))
	if latest != nil {
		for _, tag := range latest.Tags {
			tagById[tag.Id] = tag
		}
		for _, prod := range latest.Products {
			productById[prod.Id] = prod
		}
	}
	for _, tag := range idx.Tags {
		tagById[tag.Id] = tag
	}
	for _, prod := range idx.Products {
		productById[prod.Id] = prod
	}

	labelsByBundle := make(map[string]string, len(idx.Bundles))
	activeBundles := make(map[string]bool, len(idx.Bundles))
	for _, b := range idx.Bundles {
		totalVersions += len(b.Versions)
		activeBundles[b.Id] = true
		if label := formatBundleContextLabel(b, productById, tagById); label != "" {
			labelsByBundle[b.Id] = label
		}
	}
	if latest != nil {
		for _, b := range latest.Bundles {
			if activeBundles[b.Id] {
				continue
			}
			if label := formatBundleContextLabel(b, productById, tagById); label != "" {
				labelsByBundle[b.Id] = label
			}
		}
	}

	var b strings.Builder
	fmt.Fprintf(&b, "Release `%s` — %s (%s total).\n",
		idx.ReleaseId,
		pluralCount(len(idx.Bundles), "bundle", "bundles"),
		pluralCount(totalVersions, "version", "versions"),
	)
	if len(diff.Added) > 0 {
		lines := formatReleaseSectionLines(diff.Added, labelsByBundle)
		fmt.Fprintf(&b, "\n### Bundles added — %s (%s)\n",
			pluralCount(len(lines), "bundle", "bundles"),
			pluralCount(len(diff.Added), "version", "versions"),
		)
		for _, line := range lines {
			fmt.Fprintf(&b, "- %s\n", line)
		}
	}
	if len(diff.BundlesUpdated) > 0 {
		bundles := uniqueSortedStrings(diff.BundlesUpdated)
		sortBundlesByLabel(bundles, labelsByBundle)
		fmt.Fprintf(&b, "\n### Bundles updated — %s\n", pluralCount(len(bundles), "bundle", "bundles"))
		for _, bundleId := range bundles {
			if label := labelsByBundle[bundleId]; label != "" {
				fmt.Fprintf(&b, "- [%s]: `%s`\n", label, bundleId)
			} else {
				fmt.Fprintf(&b, "- `%s`\n", bundleId)
			}
		}
	}
	if len(diff.Removed) > 0 {
		lines := formatReleaseSectionLines(diff.Removed, labelsByBundle)
		fmt.Fprintf(&b, "\n### Bundles removed — %s (%s)\n",
			pluralCount(len(lines), "bundle", "bundles"),
			pluralCount(len(diff.Removed), "version", "versions"),
		)
		for _, line := range lines {
			fmt.Fprintf(&b, "- %s\n", line)
		}
	}
	writeReleaseListSection(&b, "Products added", "product", "products", diff.ProductsAdded)
	writeReleaseListSection(&b, "Products updated", "product", "products", diff.ProductsUpdated)
	writeReleaseListSection(&b, "Products removed", "product", "products", diff.ProductsRemoved)
	writeReleaseListSection(&b, "Categories added", "category", "categories", diff.CategoriesAdded)
	writeReleaseListSection(&b, "Categories updated", "category", "categories", diff.CategoriesUpdated)
	writeReleaseListSection(&b, "Categories removed", "category", "categories", diff.CategoriesRemoved)
	writeReleaseListSection(&b, "Tags added", "tag", "tags", diff.TagsAdded)
	writeReleaseListSection(&b, "Tags updated", "tag", "tags", diff.TagsUpdated)
	writeReleaseListSection(&b, "Tags removed", "tag", "tags", diff.TagsRemoved)
	return b.String()
}

func formatBundleContextLabel(b Bundle, productById map[string]Product, tagById map[string]Tag) string {
	var parts []string
	if prod, ok := productById[b.ProductId]; ok && prod.Name != "" {
		parts = append(parts, prod.Name)
	}
	var resolved []Tag
	for _, tid := range b.Tags {
		if tag, ok := tagById[tid]; ok && tag.Name.Primary() != "" {
			resolved = append(resolved, tag)
		}
	}
	slices.SortFunc(resolved, func(a, b Tag) int {
		return CompareTagOrder(a.Weight, a.Name.Primary(), a.Id, b.Weight, b.Name.Primary(), b.Id)
	})
	for _, tag := range resolved {
		parts = append(parts, tag.Name.Primary())
	}
	return strings.Join(parts, ", ")
}

func sortBundlesByLabel(bundleIds []string, labelsByBundle map[string]string) {
	slices.SortFunc(bundleIds, func(a, b string) int {
		la, lb := labelsByBundle[a], labelsByBundle[b]
		if (la == "") != (lb == "") {
			if la != "" {
				return -1
			}
			return 1
		}
		if c := compareStringsFold(la, lb); c != 0 {
			return c
		}
		return compareStringsFold(a, b)
	})
}

func uniqueSortedStrings(values []string) []string {
	out := slices.Clone(values)
	slices.SortFunc(out, compareStringsFold)
	return slices.Compact(out)
}

func writeReleaseListSection(b *strings.Builder, heading, singular, plural string, names []string) {
	if len(names) == 0 {
		return
	}
	items := uniqueSortedStrings(names)
	fmt.Fprintf(b, "\n### %s — %s\n", heading, pluralCount(len(items), singular, plural))
	for _, name := range items {
		fmt.Fprintf(b, "- %s\n", name)
	}
}

func pluralCount(count int, singular, plural string) string {
	if count == 1 {
		return "1 " + singular
	}
	return fmt.Sprintf("%d %s", count, plural)
}

func formatReleaseSectionLines(refs []VersionRef, labelsByBundle map[string]string) []string {
	byBundle := make(map[string][]VersionRef)
	bundleIds := make([]string, 0)
	for _, ref := range refs {
		if _, exists := byBundle[ref.BundleId]; !exists {
			bundleIds = append(bundleIds, ref.BundleId)
		}
		byBundle[ref.BundleId] = append(byBundle[ref.BundleId], ref)
	}
	sortBundlesByLabel(bundleIds, labelsByBundle)

	lines := make([]string, 0, len(bundleIds))
	for _, bundleId := range bundleIds {
		vers := slices.Clone(byBundle[bundleId])
		slices.SortFunc(vers, func(a, b VersionRef) int {
			if cmp := compareNatural(a.Version, b.Version); cmp != 0 {
				return cmp
			}
			return compareNatural(a.Build, b.Build)
		})
		parts := make([]string, len(vers))
		for i, ref := range vers {
			parts[i] = formatVersionTag(ref)
		}
		joined := strings.Join(parts, "; ")
		if label := labelsByBundle[bundleId]; label != "" {
			lines = append(lines, fmt.Sprintf("[%s]: `%s` %s", label, bundleId, joined))
		} else {
			lines = append(lines, fmt.Sprintf("`%s` %s", bundleId, joined))
		}
	}
	return lines
}

func formatVersionTag(ref VersionRef) string {
	ver := ref.Version
	if ver != "" && !strings.HasPrefix(ver, "v") && !strings.HasPrefix(ver, "V") {
		ver = "v" + ver
	}
	if ref.Build != "" && ref.Build != ref.Version {
		return fmt.Sprintf("%s (`%s`)", ver, ref.Build)
	}
	return ver
}

func compareStringsFold(a, b string) int {
	if c := strings.Compare(strings.ToLower(a), strings.ToLower(b)); c != 0 {
		return c
	}
	return strings.Compare(a, b)
}

func mergeBundleMetadata(dst *Bundle, src Bundle, preferSrc bool) {
	if preferSrc {
		if src.Name != "" {
			dst.Name = src.Name
		}
		if src.AppStoreId > 0 {
			dst.AppStoreId = src.AppStoreId
		}
		if src.DeveloperName != "" {
			dst.DeveloperName = src.DeveloperName
		}
		if src.DeveloperId > 0 {
			dst.DeveloperId = src.DeveloperId
		}
		if src.Icon != "" {
			dst.Icon = src.Icon
		}
		return
	}
	if dst.Name == "" && src.Name != "" {
		dst.Name = src.Name
	}
	if dst.AppStoreId == 0 && src.AppStoreId > 0 {
		dst.AppStoreId = src.AppStoreId
	}
	if dst.DeveloperName == "" && src.DeveloperName != "" {
		dst.DeveloperName = src.DeveloperName
	}
	if dst.DeveloperId == 0 && src.DeveloperId > 0 {
		dst.DeveloperId = src.DeveloperId
	}
	if dst.Icon == "" && src.Icon != "" {
		dst.Icon = src.Icon
	}
}

func removeExactString(items []string, target string) []string {
	var kept []string
	for _, item := range items {
		if item != target {
			kept = append(kept, item)
		}
	}
	return kept
}

func sanitizeAssetSegment(s string) string {
	var b strings.Builder
	prevDot := false
	for i := range len(s) {
		c := s[i]
		ok := (c >= 'a' && c <= 'z') || (c >= 'A' && c <= 'Z') || (c >= '0' && c <= '9') || c == '-' || c == '_'
		if ok {
			b.WriteByte(c)
			prevDot = false
			continue
		}
		if !prevDot {
			b.WriteByte('.')
			prevDot = true
		}
	}
	out := strings.Trim(b.String(), ".-")
	if out == "" {
		return "unknown"
	}
	return out
}

func uniqueNonEmpty(items []string) []string {
	return appendUniqueStrings(nil, items)
}

func appendUniqueStrings(dst []string, items []string) []string {
	seen := make(map[string]bool, len(dst)+len(items))
	for _, item := range dst {
		seen[item] = true
	}
	for _, item := range items {
		trimmed := strings.TrimSpace(item)
		if trimmed == "" || seen[trimmed] {
			continue
		}
		seen[trimmed] = true
		dst = append(dst, trimmed)
	}
	return dst
}
