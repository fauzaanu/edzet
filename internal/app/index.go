package app

import (
	"cmp"
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"maps"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"sync"

	"edzet/internal/browser/trail"
	"edzet/internal/canvas"
	"edzet/internal/design"
	"edzet/internal/model"
	"edzet/internal/store"
	"edzet/internal/vault"
)

// VaultIndex is the read-only, in-memory index of the open vault: every
// document's frontmatter metadata, wikilinks, tags, tasks and headings. It
// is rebuilt when a vault opens and updated for the changed documents of
// each published workspace change, whether the change came from the app,
// MCP, a plugin or the background disk scan. Plugins query it through the
// plugin host and never reach SQLite. Bodies are not kept.
type VaultIndex struct {
	// syncMu orders updates. It is taken before Workspace.vaultMu.
	syncMu sync.Mutex

	mu      sync.RWMutex
	project string
	root    string
	docs    map[string]*indexEntry
	folders map[string]string // id to name
	links   *linkIndex        // derived from docs and folders, rebuilt after a change
}

type indexEntry struct {
	doc   model.IndexedDocument
	tasks []vault.IndexedTask
	// content changes when the body, kind, direction or design changes.
	content [sha256.Size]byte
}

// linkIndex resolves link targets and holds the reverse links.
type linkIndex struct {
	byName    map[string]string // lowercased title, or "folder/title", to id
	backlinks map[string][]model.Backlink
}

func folderOf(id *string) string {
	if id == nil {
		return ""
	}
	return *id
}

// ---- Keeping the index current ----

// syncIndex brings the index in line with a change that was just committed
// and returns the typed deltas for its event.
func (w *Workspace) syncIndex(event *changeSet) []model.VaultDelta {
	ix := &w.index
	ix.syncMu.Lock()
	defer ix.syncMu.Unlock()
	ctx := context.Background()

	// The vault lock keeps a write from landing between the reads below.
	w.vaultMu.Lock()
	defer w.vaultMu.Unlock()
	root, project := w.opened, w.activeProject
	if root == "" {
		project = ""
	}
	ix.mu.RLock()
	oldProject, oldRoot := ix.project, ix.root
	ix.mu.RUnlock()

	var deltas []model.VaultDelta
	if project != oldProject || root != oldRoot || event.Operation == "open_folder" {
		if oldProject != "" && (project != oldProject || root != oldRoot) {
			deltas = append(deltas, model.VaultDelta{Kind: model.DeltaVaultClose, ID: oldProject, OldTitle: filepath.Base(oldRoot)})
		}
		docs, folders := w.readIndex(ctx, root, project, nil, event.docs, event.parsedFiles, true)
		ix.mu.Lock()
		ix.project, ix.root, ix.docs, ix.folders, ix.links = project, root, docs, folders, nil
		ix.links = ix.buildLinks()
		ix.mu.Unlock()
		if project != "" {
			deltas = append(deltas, model.VaultDelta{Kind: model.DeltaVaultOpen, ID: project, NewTitle: filepath.Base(root)})
		}
		return deltas
	}
	if event.media != "" || event.Operation == "import_media" || event.Operation == "delete_media" {
		deltas = append(deltas, model.VaultDelta{Kind: model.DeltaMediaChange, ID: event.media})
	}
	if project == "" || (len(event.DocumentIDs) == 0 && len(event.EntityIDs) == 0) {
		return deltas
	}

	readFolders := event.Operation != "update_document" && event.Operation != "set_document_meta" && event.Operation != "apply_inline_action"
	var preloadedDocs map[string]model.Document
	switch event.Operation {
	case "create_document", "update_document", "move_document", "duplicate_document",
		"apply_template", "restore_revision", "apply_inline_action", "set_document_meta":
		preloadedDocs = event.docs
	}
	fresh, folders := w.readIndex(ctx, root, project, event.DocumentIDs, preloadedDocs, event.parsedFiles, readFolders)
	ix.mu.Lock()
	defer ix.mu.Unlock()
	foldersChanged := false
	if readFolders {
		for _, id := range sortedKeys(ix.folders, folders) {
			before, was := ix.folders[id]
			after, is := folders[id]
			if was != is || before != after {
				deltas = append(deltas, model.VaultDelta{Kind: model.DeltaFolderChange, ID: id, OldTitle: before, NewTitle: after})
			}
		}
		foldersChanged = !maps.Equal(ix.folders, folders)
		ix.folders = folders
	}
	if ix.docs == nil {
		ix.docs = map[string]*indexEntry{}
	}
	rebuildLinks := foldersChanged || ix.links == nil
	type linkEdit struct {
		id     string
		before *indexEntry
		after  *indexEntry
	}
	var incrementalLinks []linkEdit
	for _, id := range event.DocumentIDs {
		before, after := ix.docs[id], fresh[id]
		deltas = append(deltas, documentDeltas(id, before, after)...)
		switch {
		case after != nil:
			ix.docs[id] = after
		case before != nil:
			delete(ix.docs, id)
		default:
			continue
		}
		if rebuildLinks {
			continue
		}
		// If title or folder changed, or doc was created/deleted, rebuild byName cleanly.
		if before == nil || after == nil || before.doc.Title != after.doc.Title || folderOf(before.doc.FolderID) != folderOf(after.doc.FolderID) {
			rebuildLinks = true
			continue
		}
		// Otherwise only incrementally update backlinks if this doc's outgoing links changed.
		if !slices.Equal(before.doc.Links, after.doc.Links) {
			incrementalLinks = append(incrementalLinks, linkEdit{id: id, before: before, after: after})
		}
	}
	if rebuildLinks {
		ix.links = ix.buildLinks()
	} else if len(incrementalLinks) > 0 {
		for _, edit := range incrementalLinks {
			ix.updateLinksForDoc(edit.id, edit.before, edit.after)
		}
	}
	return deltas
}

func sortedKeys(maps ...map[string]string) []string {
	var keys []string
	for _, m := range maps {
		for key := range m {
			keys = append(keys, key)
		}
	}
	slices.Sort(keys)
	return slices.Compact(keys)
}

// documentDeltas names what changed between two index entries of a document.
func documentDeltas(id string, before, after *indexEntry) []model.VaultDelta {
	switch {
	case before == nil && after == nil:
		return nil
	case before == nil:
		return []model.VaultDelta{{Kind: model.DeltaDocCreate, ID: id, NewFolderID: folderOf(after.doc.FolderID), NewTitle: after.doc.Title}}
	case after == nil:
		return []model.VaultDelta{{Kind: model.DeltaDocDelete, ID: id, OldFolderID: folderOf(before.doc.FolderID), OldTitle: before.doc.Title}}
	}
	base := model.VaultDelta{ID: id, OldFolderID: folderOf(before.doc.FolderID), NewFolderID: folderOf(after.doc.FolderID),
		OldTitle: before.doc.Title, NewTitle: after.doc.Title}
	var deltas []model.VaultDelta
	add := func(kind model.VaultDeltaKind) *model.VaultDelta {
		delta := base
		delta.Kind = kind
		deltas = append(deltas, delta)
		return &deltas[len(deltas)-1]
	}
	if before.doc.Title != after.doc.Title {
		add(model.DeltaDocRename)
	}
	if base.OldFolderID != base.NewFolderID {
		add(model.DeltaDocMove)
	}
	if before.content != after.content {
		add(model.DeltaDocUpdate)
	}
	var namespaces []string
	for ns, values := range after.doc.Meta {
		if !reflect.DeepEqual(before.doc.Meta[ns], values) {
			namespaces = append(namespaces, ns)
		}
	}
	for ns := range before.doc.Meta {
		if _, kept := after.doc.Meta[ns]; !kept {
			namespaces = append(namespaces, ns)
		}
	}
	if len(namespaces) > 0 {
		slices.Sort(namespaces)
		add(model.DeltaDocMeta).Namespaces = namespaces
	}
	return deltas
}

// readIndex reads index entries from the domain store and the vault files.
// ids limits it to those documents; nil reads the whole project. preloadedDocs
// and preloadedFiles allow callers that already loaded/parsed documents and
// files to skip redundant SQLite queries and disk reads. The caller holds vaultMu.
func (w *Workspace) readIndex(ctx context.Context, root, project string, ids []string, preloadedDocs map[string]model.Document, preloadedFiles map[string]*vault.File, readFolders bool) (map[string]*indexEntry, map[string]string) {
	docs, folders := map[string]*indexEntry{}, map[string]string{}
	if project == "" {
		return docs, folders
	}
	if readFolders {
		if listed, err := w.store.ListFolders(ctx, project, nil); err == nil {
			for _, folder := range listed {
				folders[folder.ID] = folder.Name
			}
		}
	}
	var documents []model.Document
	if ids == nil {
		documents, _ = w.store.ListProjectDocuments(ctx, project)
	} else {
		for _, id := range ids {
			if preloadedDocs != nil {
				if doc, ok := preloadedDocs[id]; ok {
					// Deleted documents still appear in event.docs (with pre-delete data),
					// so only trust preloadedDocs when the operation didn't delete it.
					if doc.ProjectID == project && doc.DeletedAt == nil {
						documents = append(documents, doc)
						continue
					}
				}
			}
			document, err := w.store.GetDocument(ctx, id)
			if err == nil && document.ProjectID == project {
				documents = append(documents, document)
			} else if err != nil && !errors.Is(err, model.ErrNotFound) {
				// Keep what is indexed when the store cannot answer.
				w.index.mu.RLock()
				if kept := w.index.docs[id]; kept != nil {
					docs[id] = kept
				}
				w.index.mu.RUnlock()
			}
		}
	}
	if len(documents) == 0 {
		return docs, folders
	}
	// Check if every document already has a preloaded vault.File so we can
	// skip VaultEntries and vault.Open completely.
	needDisk := false
	for _, document := range documents {
		if preloadedFiles == nil || preloadedFiles[document.ID] == nil {
			needDisk = true
			break
		}
	}
	var paths map[string]string
	var disk *vault.Disk
	if needDisk {
		paths = map[string]string{}
		if len(documents) == 1 {
			if entry, err := w.store.VaultDocumentEntry(ctx, project, documents[0].ID); err == nil {
				paths[documents[0].ID] = entry.Path
			}
		} else if entries, err := w.store.VaultEntries(ctx, project); err == nil {
			for _, entry := range entries {
				if !entry.Directory {
					paths[entry.ID] = entry.Path
				}
			}
		}
		if root != "" {
			if opened, err := vault.Open(root); err == nil {
				disk = opened
				defer disk.Close()
			}
		}
	}
	for _, document := range documents {
		var file *vault.File
		if preloadedFiles != nil {
			file = preloadedFiles[document.ID]
		}
		if file == nil && disk != nil {
			if path := paths[document.ID]; path != "" {
				if raw, err := disk.Read(path); err == nil {
					if parsed, err := vault.Parse(path, raw); err == nil {
						file = &parsed
					}
				}
			}
		}
		docs[document.ID] = newIndexEntry(document, file)
	}
	return docs, folders
}

func newIndexEntry(document model.Document, file *vault.File) *indexEntry {
	entry := &indexEntry{doc: model.IndexedDocument{ID: document.ID, FolderID: document.FolderID, Kind: string(document.Kind),
		Title: document.Title, Direction: string(document.Direction), Version: document.Version,
		CreatedAt: document.CreatedAt, UpdatedAt: document.UpdatedAt,
		Meta: map[string]map[string]any{}, Tags: []string{}, Links: []model.WikiLink{}, Headings: []model.DocumentHeading{}}}
	hash := sha256.New()
	fmt.Fprintf(hash, "%s\x00%s\x00", document.Kind, document.Direction)
	if document.HTMLCSS != nil {
		hash.Write([]byte(*document.HTMLCSS))
	}
	hash.Write([]byte{0})
	hash.Write(model.LayoutJSON(document.Layout))
	hash.Write([]byte{0})
	hash.Write([]byte(document.Body))
	hash.Sum(entry.content[:0])

	tags := map[string]bool{}
	addTag := func(tag string) {
		if tag = vault.NormalizeTag(tag); tag != "" && !tags[tag] {
			tags[tag] = true
			entry.doc.Tags = append(entry.doc.Tags, tag)
		}
	}
	// A deck or a workbook stores structured data, not prose to scan.
	if document.Kind == model.DocumentDesign {
		for _, id := range design.ExtractBacklinkDocIDs(document.Body) {
			entry.doc.Links = append(entry.doc.Links, model.WikiLink{Target: id})
		}
	} else if document.Kind == model.DocumentCanvas {
		for _, targetID := range canvas.ExtractBacklinkDocIDs(document.Body) {
			entry.doc.Links = append(entry.doc.Links, model.WikiLink{Target: targetID})
		}
		for _, text := range canvas.ExtractNoteTexts(document.Body) {
			parsed := vault.ParseIndex(text)
			if len(parsed.Links) > 0 {
				entry.doc.Links = append(entry.doc.Links, parsed.Links...)
			}
			for _, tag := range parsed.Tags {
				addTag(tag)
			}
			for _, task := range parsed.Tasks {
				entry.tasks = append(entry.tasks, task)
				if task.Checked {
					entry.doc.DoneTasks++
				} else {
					entry.doc.OpenTasks++
				}
			}
		}
	} else if document.Kind != model.DocumentPresentation && document.Kind != model.DocumentSpreadsheet {
		indexBody := document.Body
		if document.Kind == model.DocumentBrowser {
			_, indexBody, _ = trail.SplitStored(document.Body)
		}
		parsed := vault.ParseIndex(indexBody)
		entry.tasks = parsed.Tasks
		if parsed.Links != nil {
			entry.doc.Links = parsed.Links
		}
		if parsed.Headings != nil {
			entry.doc.Headings = parsed.Headings
		}
		for _, tag := range parsed.Tags {
			addTag(tag)
		}
		for _, task := range parsed.Tasks {
			if task.Checked {
				entry.doc.DoneTasks++
			} else {
				entry.doc.OpenTasks++
			}
		}
	}
	if file != nil {
		if meta := file.AllMeta(); meta != nil {
			entry.doc.Meta = meta
		}
		var top any
		if found, err := file.Decode("tags", &top); found && err == nil {
			frontmatterTags(top, addTag)
		}
		for _, ns := range slices.Sorted(maps.Keys(entry.doc.Meta)) {
			frontmatterTags(entry.doc.Meta[ns]["tags"], addTag)
		}
	}
	return entry
}

// frontmatterTags reads a YAML tags value: a list, or one string of tags
// separated by commas or spaces.
func frontmatterTags(value any, add func(string)) {
	switch tags := value.(type) {
	case string:
		for _, tag := range strings.FieldsFunc(tags, func(r rune) bool { return r == ',' || r == ' ' || r == '\t' || r == '\n' }) {
			add(tag)
		}
	case []any:
		for _, tag := range tags {
			if text, ok := tag.(string); ok {
				add(text)
			}
		}
	case []string:
		for _, tag := range tags {
			add(tag)
		}
	}
}

// ---- Links ----

func nameKey(name string) string { return strings.ToLower(strings.TrimSpace(name)) }

// derived returns the link index. The caller holds mu.
func (ix *VaultIndex) derived() *linkIndex {
	if ix.links != nil {
		return ix.links
	}
	return ix.buildLinks()
}

// updateLinksForDoc incrementally updates ix.links.backlinks for a single
// document whose title and folder did not change. The caller holds mu.
func (ix *VaultIndex) updateLinksForDoc(id string, before, after *indexEntry) {
	links := ix.links
	if links == nil {
		ix.links = ix.buildLinks()
		return
	}
	cleared := map[string]bool{}
	for _, link := range before.doc.Links {
		target := links.resolve(ix, id, link)
		if target == "" || target == id || cleared[target] {
			continue
		}
		cleared[target] = true
		existing := links.backlinks[target]
		filtered := slices.DeleteFunc(existing, func(b model.Backlink) bool { return b.SourceID == id })
		if len(filtered) == 0 {
			delete(links.backlinks, target)
		} else {
			links.backlinks[target] = filtered
		}
	}
	for _, link := range after.doc.Links {
		target := links.resolve(ix, id, link)
		if target == "" || target == id {
			continue
		}
		link.ResolvedID = target
		links.backlinks[target] = append(links.backlinks[target], model.Backlink{
			SourceID:    id,
			SourceTitle: after.doc.Title,
			Link:        link,
		})
	}
}

// buildLinks resolves every link once. The caller holds mu.
func (ix *VaultIndex) buildLinks() *linkIndex {
	links := &linkIndex{byName: map[string]string{}, backlinks: map[string][]model.Backlink{}}
	ids := make([]string, 0, len(ix.docs))
	for id := range ix.docs {
		ids = append(ids, id)
	}
	// The oldest document wins a title shared by several.
	slices.SortFunc(ids, func(a, b string) int {
		return cmp.Or(cmp.Compare(ix.docs[a].doc.CreatedAt, ix.docs[b].doc.CreatedAt), cmp.Compare(a, b))
	})
	name := func(key, id string) {
		if _, taken := links.byName[key]; !taken && key != "" {
			links.byName[key] = id
		}
	}
	for _, id := range ids {
		doc := ix.docs[id].doc
		name(nameKey(doc.Title), id)
		if folder := ix.folders[folderOf(doc.FolderID)]; folder != "" {
			name(nameKey(folder)+"/"+nameKey(doc.Title), id)
		}
	}
	for _, id := range ids {
		doc := ix.docs[id].doc
		for _, link := range doc.Links {
			target := links.resolve(ix, id, link)
			if target == "" || target == id {
				continue
			}
			link.ResolvedID = target
			links.backlinks[target] = append(links.backlinks[target], model.Backlink{SourceID: id, SourceTitle: doc.Title, Link: link})
		}
	}
	return links
}

// resolve names the document a link points at: by id, by title, or by
// "Folder/Title", ignoring case and a document file extension. A link with
// only a heading points at its own document.
func (links *linkIndex) resolve(ix *VaultIndex, source string, link model.WikiLink) string {
	if link.Target == "" {
		return source
	}
	if _, ok := ix.docs[link.Target]; ok {
		return link.Target
	}
	key := nameKey(filepath.ToSlash(link.Target))
	for _, extension := range append(vault.Extensions(), ".md") {
		if trimmed, found := strings.CutSuffix(key, extension); found {
			key = strings.TrimSpace(trimmed)
			break
		}
	}
	return links.byName[strings.TrimPrefix(key, "/")]
}

func (ix *VaultIndex) resolved(id string, links *linkIndex) []model.WikiLink {
	entry := ix.docs[id]
	out := make([]model.WikiLink, len(entry.doc.Links))
	for i, link := range entry.doc.Links {
		link.ResolvedID = links.resolve(ix, id, link)
		out[i] = link
	}
	return out
}

// view copies an entry for a caller, with its links resolved.
func (ix *VaultIndex) view(entry *indexEntry, links *linkIndex) model.IndexedDocument {
	doc := entry.doc
	doc.Links = ix.resolved(doc.ID, links)
	doc.Tags = slices.Clone(doc.Tags)
	doc.Headings = slices.Clone(doc.Headings)
	return doc
}

// ---- Queries, for the plugin host ----

// QueryIndex lists the open vault's indexed documents that pass the filter.
func (w *Workspace) QueryIndex(query model.IndexQuery) ([]model.IndexedDocument, error) {
	switch query.HasTask {
	case "", "open", "done", "any":
	default:
		return nil, invalid("hasTask must be open, done or any")
	}
	switch query.SortBy {
	case "", "updatedAt", "createdAt", "title":
	default:
		return nil, invalid("sortBy must be updatedAt, createdAt or title")
	}
	if query.Limit < 0 {
		return nil, invalid("limit cannot be negative")
	}
	tag := vault.NormalizeTag(query.Tag)
	ix := &w.index
	ix.mu.RLock()
	defer ix.mu.RUnlock()
	var found []*indexEntry
	for _, entry := range ix.docs {
		doc := entry.doc
		switch {
		case len(query.IDs) > 0 && !slices.Contains(query.IDs, doc.ID),
			len(query.Kinds) > 0 && !slices.Contains(query.Kinds, doc.Kind),
			query.Root && doc.FolderID != nil,
			query.FolderID != nil && *query.FolderID != "" && folderOf(doc.FolderID) != *query.FolderID,
			tag != "" && !slices.Contains(doc.Tags, tag),
			query.HasTask == "open" && doc.OpenTasks == 0,
			query.HasTask == "done" && doc.DoneTasks == 0,
			query.HasTask == "any" && doc.OpenTasks+doc.DoneTasks == 0,
			!metaMatches(doc.Meta, query.Meta):
			continue
		}
		found = append(found, entry)
	}
	slices.SortFunc(found, func(a, b *indexEntry) int {
		order := 0
		switch query.SortBy {
		case "title":
			order = cmp.Compare(strings.ToLower(a.doc.Title), strings.ToLower(b.doc.Title))
		case "createdAt":
			order = cmp.Compare(b.doc.CreatedAt, a.doc.CreatedAt)
		default:
			order = cmp.Compare(b.doc.UpdatedAt, a.doc.UpdatedAt)
		}
		return cmp.Or(order, cmp.Compare(a.doc.ID, b.doc.ID))
	})
	if query.Limit > 0 && len(found) > query.Limit {
		found = found[:query.Limit]
	}
	links := ix.derived()
	out := make([]model.IndexedDocument, len(found))
	for i, entry := range found {
		out[i] = ix.view(entry, links)
	}
	return out, nil
}

// metaMatches reports whether a document's metadata passes every predicate.
// A key is "namespace.key" or a deeper dotted path. A nil wanted value asks
// for the key to be absent, a list for any one of its values, and a list in
// the document matches when it contains the wanted value.
func metaMatches(meta map[string]map[string]any, want map[string]any) bool {
	for path, wanted := range want {
		ns, rest, _ := strings.Cut(path, ".")
		var value any
		if rest == "" {
			if values, ok := meta[ns]; ok {
				value = values
			}
		} else {
			value = metaValue(meta[ns], rest)
		}
		if !valueMatches(value, wanted) {
			return false
		}
	}
	return true
}

func metaValue(values map[string]any, path string) any {
	if values == nil {
		return nil
	}
	// A key that itself holds dots is tried whole first.
	if value, ok := values[path]; ok {
		return value
	}
	key, rest, nested := strings.Cut(path, ".")
	if !nested {
		return nil
	}
	child, _ := values[key].(map[string]any)
	return metaValue(child, rest)
}

func valueMatches(value, wanted any) bool {
	if wanted == nil {
		return value == nil
	}
	if options, ok := wanted.([]any); ok {
		return slices.ContainsFunc(options, func(option any) bool { return option != nil && valueMatches(value, option) })
	}
	if items, ok := value.([]any); ok {
		return slices.ContainsFunc(items, func(item any) bool { return scalarEqual(item, wanted) })
	}
	return scalarEqual(value, wanted)
}

// scalarEqual compares YAML and JSON scalars: an integer read from YAML
// equals the same number sent as a JSON float.
func scalarEqual(a, b any) bool {
	if x, ok := number(a); ok {
		y, ok := number(b)
		return ok && x == y
	}
	switch x := a.(type) {
	case string:
		y, ok := b.(string)
		return ok && x == y
	case bool:
		y, ok := b.(bool)
		return ok && x == y
	}
	return false
}

func number(value any) (float64, bool) {
	switch n := value.(type) {
	case int:
		return float64(n), true
	case int64:
		return float64(n), true
	case uint64:
		return float64(n), true
	case float64:
		return n, true
	case float32:
		return float64(n), true
	}
	return 0, false
}

// IndexedDocument returns one document of the index, or not found.
func (w *Workspace) IndexedDocument(id string) (model.IndexedDocument, error) {
	ix := &w.index
	ix.mu.RLock()
	defer ix.mu.RUnlock()
	entry := ix.docs[id]
	if entry == nil {
		return model.IndexedDocument{}, &model.Error{Code: model.ErrNotFound, Message: "document is not in the open vault: " + id}
	}
	return ix.view(entry, ix.derived()), nil
}

// OutgoingLinks lists a document's wikilinks in body order.
func (w *Workspace) OutgoingLinks(id string) ([]model.WikiLink, error) {
	doc, err := w.IndexedDocument(id)
	return doc.Links, err
}

// Backlinks lists the links other documents make to this one.
func (w *Workspace) Backlinks(id string) ([]model.Backlink, error) {
	ix := &w.index
	ix.mu.RLock()
	defer ix.mu.RUnlock()
	if ix.docs[id] == nil {
		return nil, &model.Error{Code: model.ErrNotFound, Message: "document is not in the open vault: " + id}
	}
	found := slices.Clone(ix.derived().backlinks[id])
	if found == nil {
		found = []model.Backlink{}
	}
	slices.SortStableFunc(found, func(a, b model.Backlink) int {
		return cmp.Or(cmp.Compare(strings.ToLower(a.SourceTitle), strings.ToLower(b.SourceTitle)), cmp.Compare(a.SourceID, b.SourceID),
			cmp.Compare(a.Link.Offset, b.Link.Offset))
	})
	return found, nil
}

// UnresolvedLinks lists the link targets that name no document, most linked
// first. Embeds are left out: they usually name media.
func (w *Workspace) UnresolvedLinks() []model.UnresolvedLink {
	ix := &w.index
	ix.mu.RLock()
	defer ix.mu.RUnlock()
	links := ix.derived()
	byTarget := map[string]*model.UnresolvedLink{}
	for id, entry := range ix.docs {
		for _, link := range entry.doc.Links {
			if link.Embed || links.resolve(ix, id, link) != "" {
				continue
			}
			key := nameKey(link.Target)
			item := byTarget[key]
			if item == nil {
				item = &model.UnresolvedLink{Target: link.Target}
				byTarget[key] = item
			}
			item.Count++
			if !slices.Contains(item.SourceIDs, id) {
				item.SourceIDs = append(item.SourceIDs, id)
			}
		}
	}
	out := make([]model.UnresolvedLink, 0, len(byTarget))
	for _, item := range byTarget {
		slices.Sort(item.SourceIDs)
		out = append(out, *item)
	}
	slices.SortFunc(out, func(a, b model.UnresolvedLink) int {
		return cmp.Or(cmp.Compare(b.Count, a.Count), cmp.Compare(nameKey(a.Target), nameKey(b.Target)))
	})
	return out
}

// LinkGraph returns every document as a node and one edge per linked pair.
func (w *Workspace) LinkGraph() model.LinkGraph {
	ix := &w.index
	ix.mu.RLock()
	defer ix.mu.RUnlock()
	links := ix.derived()
	graph := model.LinkGraph{Nodes: make([]model.GraphNode, 0, len(ix.docs)), Edges: []model.GraphEdge{}}
	counts := map[[2]string]int{}
	for id, entry := range ix.docs {
		graph.Nodes = append(graph.Nodes, model.GraphNode{ID: id, Title: entry.doc.Title, Kind: entry.doc.Kind, FolderID: entry.doc.FolderID})
		for _, link := range entry.doc.Links {
			if target := links.resolve(ix, id, link); target != "" && target != id {
				counts[[2]string{id, target}]++
			}
		}
	}
	for pair, count := range counts {
		graph.Edges = append(graph.Edges, model.GraphEdge{Source: pair[0], Target: pair[1], Count: count})
	}
	slices.SortFunc(graph.Nodes, func(a, b model.GraphNode) int { return cmp.Compare(a.ID, b.ID) })
	slices.SortFunc(graph.Edges, func(a, b model.GraphEdge) int {
		return cmp.Or(cmp.Compare(a.Source, b.Source), cmp.Compare(a.Target, b.Target))
	})
	return graph
}

// ---- Tags and tasks ----

// TagCounts lists every tag with the number of documents that carry it,
// most used first.
func (w *Workspace) TagCounts() []model.TagCount {
	ix := &w.index
	ix.mu.RLock()
	defer ix.mu.RUnlock()
	counts := map[string]int{}
	for _, entry := range ix.docs {
		for _, tag := range entry.doc.Tags {
			counts[tag]++
		}
	}
	out := make([]model.TagCount, 0, len(counts))
	for tag, count := range counts {
		out = append(out, model.TagCount{Tag: tag, Count: count})
	}
	slices.SortFunc(out, func(a, b model.TagCount) int { return cmp.Or(cmp.Compare(b.Count, a.Count), cmp.Compare(a.Tag, b.Tag)) })
	return out
}

// Tasks lists the vault's Markdown tasks by document title, then line.
func (w *Workspace) Tasks(query model.TaskQuery) []model.VaultTask {
	ix := &w.index
	ix.mu.RLock()
	defer ix.mu.RUnlock()
	out := []model.VaultTask{}
	for id, entry := range ix.docs {
		folder := folderOf(entry.doc.FolderID)
		if (query.DocumentID != "" && query.DocumentID != id) || (query.Root && folder != "") ||
			(query.FolderID != nil && *query.FolderID != "" && *query.FolderID != folder) {
			continue
		}
		for _, task := range entry.tasks {
			if query.Completed != nil && *query.Completed != task.Checked {
				continue
			}
			out = append(out, model.VaultTask{DocumentID: id, DocumentTitle: entry.doc.Title, FolderID: folder,
				Line: task.Line, Offset: task.Offset, Checked: task.Checked, Text: task.Text})
		}
	}
	slices.SortFunc(out, func(a, b model.VaultTask) int {
		return cmp.Or(cmp.Compare(strings.ToLower(a.DocumentTitle), strings.ToLower(b.DocumentTitle)),
			cmp.Compare(a.DocumentID, b.DocumentID), cmp.Compare(a.Line, b.Line))
	})
	return out
}

// ---- Search ----

// SearchDocumentsFiltered is SearchDocuments narrowed by document kind and
// metadata predicates from the vault index. With an empty query it lists the
// documents that pass the filter, newest first.
func (w *Workspace) SearchDocumentsFiltered(ctx context.Context, query string, filter model.SearchFilter) ([]model.DocumentMatch, error) {
	if filter.FolderID != nil && *filter.FolderID == "" {
		filter.FolderID = nil
	}
	if filter.Limit < 0 || filter.Limit > store.MaxSearchLimit {
		return nil, invalid("search limit must be 1 to %d", store.MaxSearchLimit)
	}
	filtered := len(filter.Kinds) > 0 || len(filter.Meta) > 0
	if strings.TrimSpace(query) != "" && !filtered {
		return w.SearchDocuments(ctx, query, filter.FolderID, filter.Limit)
	}
	limit := filter.Limit
	if limit == 0 {
		limit = store.DefaultSearchLimit
	}
	allowed, err := w.QueryIndex(model.IndexQuery{Kinds: filter.Kinds, FolderID: filter.FolderID, Meta: filter.Meta})
	if err != nil {
		return nil, err
	}
	w.index.mu.RLock()
	project := w.index.project
	w.index.mu.RUnlock()
	out := []model.DocumentMatch{}
	if strings.TrimSpace(query) == "" {
		if !filtered {
			return nil, invalid("enter a search query or a kind or meta filter")
		}
		for _, doc := range allowed[:min(limit, len(allowed))] {
			out = append(out, model.DocumentMatch{ID: doc.ID, ProjectID: project, FolderID: doc.FolderID, Kind: model.DocumentKind(doc.Kind),
				Title: doc.Title, Version: doc.Version, UpdatedAt: doc.UpdatedAt})
		}
		return out, nil
	}
	// Full-text search runs in SQLite. The index then drops what the filter
	// rules out, so the search asks for as many matches as it may return.
	matches, err := w.SearchDocuments(ctx, query, filter.FolderID, store.MaxSearchLimit)
	if err != nil {
		return nil, err
	}
	pass := make(map[string]bool, len(allowed))
	for _, doc := range allowed {
		pass[doc.ID] = true
	}
	for _, match := range matches {
		if pass[match.ID] && len(out) < limit {
			out = append(out, match)
		}
	}
	return out, nil
}
