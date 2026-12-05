package host

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"net/http"
	"os"
	"path"
	"path/filepath"
	"sort"
	"strings"
)

func spaceToolDetailPath(toolCallID string) (string, error) {
	if toolCallID == "" || len(toolCallID) > 512 || strings.ContainsAny(toolCallID, "/\\\x00") {
		return "", errors.New("invalid tool call id")
	}
	return path.Join("tool-details", spaceItemKey(toolCallID)+".json"), nil
}

func externalizeSpaceToolEvent(event Event, root string, write func(string, []byte) error) error {
	if spaceEventType(event) == "permission_request" {
		return nil
	}
	call, _ := event["toolCall"].(map[string]any)
	if call == nil {
		return nil
	}
	toolCallID := spaceString(call, "toolCallId")
	detailPath, err := spaceToolDetailPath(toolCallID)
	if err != nil {
		return err
	}
	detail := map[string]any{}
	removed := map[string]bool{}
	changed := false
	contentUpdates := map[int]string{}
	for _, key := range []string{"rawInput", "rawOutput"} {
		value, ok := call[key].(string)
		if !ok {
			continue
		}
		if len(value) <= spaceV2ToolDetailLimit {
			removed[key] = true
			continue
		}
		detail[key] = value
		call[key] = truncateSpaceArtifactText(value)
		changed = true
	}
	content, hasContent := call["content"].([]any)
	if hasContent {
		for i, raw := range content {
			item, _ := raw.(map[string]any)
			inner, _ := item["content"].(map[string]any)
			text, ok := inner["text"].(string)
			if !ok {
				continue
			}
			if len(text) <= spaceV2ToolDetailLimit {
				contentUpdates[i] = ""
				continue
			}
			contentUpdates[i] = text
			inner["text"] = truncateSpaceArtifactText(text)
			changed = true
		}
	}
	if !changed && len(removed) == 0 && !hasContent {
		return nil
	}
	full, err := resolveSpaceSessionPath(root, detailPath)
	if err != nil {
		return err
	}
	if existing, err := os.ReadFile(full); err == nil {
		var previous SpaceToolDetail
		if err := json.Unmarshal(existing, &previous); err != nil {
			return err
		}
		if previous.ToolCallID != "" && previous.ToolCallID != toolCallID {
			return errors.New("tool detail id mismatch")
		}
		for key, value := range previous.Data {
			if _, ok := detail[key]; !ok && !removed[key] {
				detail[key] = value
			}
		}
		for key := range removed {
			delete(detail, key)
		}
	} else if !errors.Is(err, os.ErrNotExist) {
		return err
	}
	if hasContent {
		contentDetails := map[int]string{}
		if existing, ok := detail["content"].([]any); ok {
			for _, raw := range existing {
				entry, _ := raw.(map[string]any)
				index, ok := entry["index"].(float64)
				if !ok {
					continue
				}
				text, _ := entry["text"].(string)
				contentDetails[int(index)] = text
			}
		}
		for index, text := range contentUpdates {
			if text == "" {
				delete(contentDetails, index)
			} else {
				contentDetails[index] = text
			}
		}
		indexes := make([]int, 0, len(contentDetails))
		for index := range contentDetails {
			indexes = append(indexes, index)
		}
		sort.Ints(indexes)
		merged := make([]any, 0, len(indexes))
		for _, index := range indexes {
			merged = append(merged, map[string]any{"index": index, "text": contentDetails[index]})
		}
		if len(merged) == 0 {
			delete(detail, "content")
		} else {
			detail["content"] = merged
		}
	}
	data, err := json.Marshal(SpaceToolDetail{ToolCallID: toolCallID, Data: detail})
	if err != nil {
		return err
	}
	call["detailRef"] = detailPath
	full, err = resolveSpaceSessionPath(root, detailPath)
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(full), 0o700); err != nil {
		return err
	}
	return write(full, data)
}

func (r *spaceSessionRepository) toolDetail(toolCallID string) (SpaceToolDetail, error) {
	rel, err := spaceToolDetailPath(toolCallID)
	if err != nil {
		return SpaceToolDetail{}, err
	}
	full, err := resolveSpaceSessionPath(r.root, rel)
	if err != nil {
		return SpaceToolDetail{}, err
	}
	data, err := os.ReadFile(full)
	if err != nil {
		return SpaceToolDetail{}, err
	}
	var detail SpaceToolDetail
	if err := json.Unmarshal(data, &detail); err != nil {
		return SpaceToolDetail{}, err
	}
	if detail.ToolCallID != "" && detail.ToolCallID != toolCallID {
		return SpaceToolDetail{}, errors.New("tool detail id mismatch")
	}
	detail.ToolCallID = toolCallID
	return detail, nil
}

func (a *API) serveSpaceArtifact(w http.ResponseWriter, r *http.Request) {
	if _, ok := a.h.spaces.get(r.PathValue("space")); !ok {
		httpError(w, http.StatusNotFound, "space not found")
		return
	}
	artifactID := r.PathValue("artifact")
	if len(artifactID) != sha256.Size*2 {
		httpError(w, http.StatusBadRequest, "invalid artifact id")
		return
	}
	if _, err := hex.DecodeString(artifactID); err != nil {
		httpError(w, http.StatusBadRequest, "invalid artifact id")
		return
	}
	found := false
	for _, sess := range a.h.spaces.sessionsOf(r.PathValue("space")) {
		if sess.ID == r.PathValue("session") {
			found = true
			break
		}
	}
	if !found {
		httpError(w, http.StatusNotFound, "session not found")
		return
	}
	full, err := resolveSpaceSessionPath(a.h.spaces.sessionDir(r.PathValue("space"), r.PathValue("session")), path.Join("artifacts", artifactID))
	if err != nil {
		httpError(w, http.StatusBadRequest, "invalid artifact path")
		return
	}
	file, err := os.Open(full)
	if err != nil {
		httpError(w, http.StatusNotFound, "artifact not found")
		return
	}
	defer file.Close()
	info, err := file.Stat()
	if err != nil || !info.Mode().IsRegular() {
		httpError(w, http.StatusNotFound, "artifact not found")
		return
	}
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.Header().Set("Content-Security-Policy", "sandbox; default-src 'none'; img-src 'self' data: blob:; style-src 'unsafe-inline'")
	w.Header().Set("Cache-Control", "private, max-age=31536000, immutable")
	http.ServeContent(w, r, artifactID, info.ModTime(), file)
}

func (a *API) GetSpaceIndexPage(id, sessionID, pageID string) (SpaceIndexPageResult, error) {
	return a.h.getSpaceIndexPage(id, sessionID, pageID)
}

func (a *API) GetSpaceIndexPageBySeq(id, sessionID string, beforeSeq int64) (SpaceIndexPageResult, error) {
	return a.h.getSpaceIndexPageBySeq(id, sessionID, beforeSeq)
}

func (a *API) GetSpaceShard(id, sessionID, itemID string) (SpaceShard, error) {
	return a.h.getSpaceShard(id, sessionID, itemID)
}

func (a *API) GetSpaceToolDetail(id, sessionID, toolCallID string) (SpaceToolDetail, error) {
	return a.h.getSpaceToolDetail(id, sessionID, toolCallID)
}

func (a *API) ResumeSpaceStream(id, sessionID string, afterSeq int64) (SpaceResumeResult, error) {
	return a.h.resumeSpaceStream(id, sessionID, afterSeq)
}

func (h *Host) spaceSessionRepository(spaceID, sessionID string) (*spaceSessionRepository, SpaceSession, error) {
	sp, ok := h.spaces.get(spaceID)
	if !ok {
		return nil, SpaceSession{}, errors.New("协作空间不存在")
	}
	sess, _, err := h.resolveSpaceSession(sp, sessionID)
	if err != nil {
		return nil, SpaceSession{}, err
	}
	repo, err := h.spaces.repositoryForRunKey(spaceRunKey(spaceID, sess.ID), false)
	if err != nil || repo == nil || repo.storageState() != SpaceStorageV2 {
		return nil, sess, errors.New("会话尚未迁移到分片存储")
	}
	return repo, sess, nil
}

func (h *Host) getSpaceIndexPage(spaceID, sessionID, pageID string) (SpaceIndexPageResult, error) {
	repo, _, err := h.spaceSessionRepository(spaceID, sessionID)
	if err != nil {
		return SpaceIndexPageResult{}, err
	}
	page, err := repo.indexPage(pageID, 0)
	if err != nil {
		return SpaceIndexPageResult{}, err
	}
	return repo.pageResult(page), nil
}

func (h *Host) getSpaceIndexPageBySeq(spaceID, sessionID string, beforeSeq int64) (SpaceIndexPageResult, error) {
	repo, _, err := h.spaceSessionRepository(spaceID, sessionID)
	if err != nil {
		return SpaceIndexPageResult{}, err
	}
	page, err := repo.indexPage("", beforeSeq)
	if err != nil {
		return SpaceIndexPageResult{}, err
	}
	return repo.pageResult(page), nil
}

func (h *Host) getSpaceShard(spaceID, sessionID, itemID string) (SpaceShard, error) {
	repo, _, err := h.spaceSessionRepository(spaceID, sessionID)
	if err != nil {
		return SpaceShard{}, err
	}
	return repo.shard(itemID)
}

func (h *Host) getSpaceToolDetail(spaceID, sessionID, toolCallID string) (SpaceToolDetail, error) {
	repo, _, err := h.spaceSessionRepository(spaceID, sessionID)
	if err != nil {
		return SpaceToolDetail{}, err
	}
	return repo.toolDetail(toolCallID)
}

func (h *Host) resumeSpaceStream(spaceID, sessionID string, afterSeq int64) (SpaceResumeResult, error) {
	repo, _, err := h.spaceSessionRepository(spaceID, sessionID)
	if err != nil {
		return SpaceResumeResult{}, err
	}
	return repo.resume(afterSeq), nil
}

func (r *spaceSessionRepository) latestSequence() int64 {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.seq
}

func (r *spaceSessionRepository) pageResult(page *SpaceIndexPage) SpaceIndexPageResult {
	items := make([]SpaceIndexItem, len(page.Items))
	copy(items, page.Items)
	result := SpaceIndexPageResult{Page: page, Items: items, LatestSeq: r.latestSequence()}
	result.HasMore = page.PrevPage != ""
	if result.HasMore && len(page.Items) > 0 {
		result.NextBeforeSeq = page.Items[0].SeqStart
	}
	return result
}

func (r *spaceSessionRepository) indexPage(pageID string, beforeSeq int64) (*SpaceIndexPage, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.latestPage == nil {
		return nil, errors.New("space index is empty")
	}
	if pageID != "" {
		page, err := r.readPage(pageID)
		if err != nil {
			return nil, err
		}
		return cloneSpaceIndexPage(page), nil
	}
	page := r.latestPage
	for {
		index := len(page.Items)
		if beforeSeq > 0 {
			index = 0
			for i, item := range page.Items {
				if item.SeqStart >= beforeSeq {
					break
				}
				index = i + 1
			}
		}
		if index > 0 || page.PrevPage == "" {
			return cloneSpaceIndexPage(page), nil
		}
		previous, err := r.readPage(page.PrevPage)
		if err != nil {
			return nil, err
		}
		page = previous
	}
}

func (r *spaceSessionRepository) shard(itemID string) (SpaceShard, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	locator, err := r.readLocator(itemID)
	if err != nil {
		return SpaceShard{}, err
	}
	events, err := readSpaceShardRef(r.root, locator.Item.Shard)
	if err != nil {
		return SpaceShard{}, err
	}
	return SpaceShard{Item: locator.Item, Events: events}, nil
}

func (r *spaceSessionRepository) resume(afterSeq int64) SpaceResumeResult {
	r.mu.Lock()
	defer r.mu.Unlock()
	result := SpaceResumeResult{LatestSeq: r.seq, Items: []SpaceIndexItem{}, Shards: []SpaceShard{}, Complete: true}
	if afterSeq > r.seq {
		result.ResetRequired = true
		return result
	}
	if r.latestPage == nil {
		result.NextAfterSeq = afterSeq
		return result
	}
	// Collect newest-first via PrevPage, which is durable before a page is
	// sealed, then replay oldest-first. NextPage is not authoritative.
	pages := []*SpaceIndexPage{r.latestPage}
	seen := map[string]bool{r.latestPage.PageID: true}
	for page := r.latestPage; page.PrevPage != ""; {
		boundary := false
		for _, item := range page.Items {
			if item.SeqStart <= afterSeq {
				boundary = true
				break
			}
		}
		if boundary {
			break
		}
		previous, err := r.readPage(page.PrevPage)
		if err != nil || seen[previous.PageID] {
			result.Complete = false
			result.ResetRequired = true
			return result
		}
		seen[previous.PageID] = true
		pages = append(pages, previous)
		page = previous
	}
	newItems := 0
	for index := len(pages) - 1; index >= 0; index-- {
		page := pages[index]
		for i := range page.Items {
			item := page.Items[i]
			if item.SeqEnd <= afterSeq {
				continue
			}
			if item.SeqStart > afterSeq && newItems >= spaceV2ResumeMaxItems {
				result.Complete = false
				result.NextAfterSeq = item.SeqStart - 1
				sortSpaceShards(result.Shards)
				return result
			}
			locator, err := r.readLocator(item.ItemID)
			if err != nil {
				result.Complete = false
				result.ResetRequired = true
				return result
			}
			if locator.Item.SeqEnd <= afterSeq {
				continue
			}
			events, err := readSpaceShardRef(r.root, locator.Item.Shard)
			if err != nil {
				result.Complete = false
				result.ResetRequired = true
				return result
			}
			result.Items = append(result.Items, locator.Item)
			result.Shards = append(result.Shards, SpaceShard{Item: locator.Item, Events: events})
			if locator.Item.SeqStart > afterSeq {
				newItems++
			}
		}
	}
	sortSpaceShards(result.Shards)
	result.NextAfterSeq = result.LatestSeq
	return result
}

func sortSpaceShards(shards []SpaceShard) {
	for i := 1; i < len(shards); i++ {
		for j := i; j > 0 && shards[j].Item.SeqStart < shards[j-1].Item.SeqStart; j-- {
			shards[j], shards[j-1] = shards[j-1], shards[j]
		}
	}
}
