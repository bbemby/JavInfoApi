package main

import (
	"context"
	"fmt"
	"github.com/jackc/pgx/v5"
	"log"
	"strings"
	"sync"
	"time"
)

func loadRelatedData(ctx context.Context, video *Video) {
	var wg sync.WaitGroup
	var mu sync.Mutex
	var errs []string

	recordErr := func(part string, err error) {
		if err == nil {
			return
		}
		mu.Lock()
		errs = append(errs, part+": "+err.Error())
		mu.Unlock()
	}

	if video.MakerID != nil && *video.MakerID > 0 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			var m Maker
			err := pool.QueryRow(ctx, "SELECT id, name_en, name_ja FROM derived_maker WHERE id = $1", video.MakerID).Scan(&m.ID, &m.NameEn, &m.NameJa)
			if err == nil {
				video.Maker = &m
			} else if err != pgx.ErrNoRows {
				recordErr("maker", err)
			}
		}()
	}

	if video.LabelID != nil && *video.LabelID > 0 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			var l Label
			err := pool.QueryRow(ctx, "SELECT id, name_en, name_ja FROM derived_label WHERE id = $1", video.LabelID).Scan(&l.ID, &l.NameEn, &l.NameJa)
			if err == nil {
				video.Label = &l
			} else if err != pgx.ErrNoRows {
				recordErr("label", err)
			}
		}()
	}

	if video.SeriesID != nil && *video.SeriesID > 0 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			var s Series
			err := pool.QueryRow(ctx, "SELECT id, name_en, name_ja FROM derived_series WHERE id = $1", video.SeriesID).Scan(&s.ID, &s.NameEn, &s.NameJa)
			if err == nil {
				video.Series = &s
			} else if err != pgx.ErrNoRows {
				recordErr("series", err)
			}
		}()
	}

	wg.Add(1)
	go func() {
		defer wg.Done()
		rows, err := pool.Query(ctx, fmt.Sprintf(`
			SELECT a.id, a.name_romaji, a.name_kanji, a.name_kana, %s, va.ordinality
			FROM derived_actress a
			JOIN derived_video_actress va ON a.id = va.actress_id
			%s
			WHERE va.content_id = $1
			ORDER BY va.ordinality
		`, effectiveActressImageSQL("a", actressAvatarOverrideAlias), actressAvatarOverrideJoinSQL("a", actressAvatarOverrideAlias)), video.ContentID)
		if err != nil {
			recordErr("actresses", err)
			return
		}
		defer rows.Close()

		for rows.Next() {
			var a Actress
			if err := rows.Scan(&a.ID, &a.NameRomaji, &a.NameKanji, &a.NameKana, &a.ImageURL, &a.Ordinality); err == nil {
				video.Actresses = append(video.Actresses, a)
			}
		}
	}()

	wg.Add(1)
	go func() {
		defer wg.Done()
		rows, err := pool.Query(ctx, `
			SELECT c.id, c.name_en, c.name_ja
			FROM derived_category c
			JOIN derived_video_category vc ON c.id = vc.category_id
			WHERE vc.content_id = $1
			ORDER BY c.name_en
		`, video.ContentID)
		if err != nil {
			recordErr("categories", err)
			return
		}
		defer rows.Close()

		for rows.Next() {
			var cat Category
			if err := rows.Scan(&cat.ID, &cat.NameEn, &cat.NameJa); err == nil {
				video.Categories = append(video.Categories, cat)
			}
		}
	}()

	// Load directors
	wg.Add(1)
	go func() {
		defer wg.Done()
		rows, err := pool.Query(ctx, `
			SELECT d.id, d.name_romaji, d.name_kanji, d.name_kana
			FROM derived_director d
			JOIN derived_video_director vd ON d.id = vd.director_id
			WHERE vd.content_id = $1
		`, video.ContentID)
		if err != nil {
			recordErr("directors", err)
			return
		}
		defer rows.Close()

		for rows.Next() {
			var d Director
			if err := rows.Scan(&d.ID, &d.NameRomaji, &d.NameKanji, &d.NameKana); err == nil {
				video.Directors = append(video.Directors, d)
			}
		}
	}()

	// Load actors (male performers)
	wg.Add(1)
	go func() {
		defer wg.Done()
		rows, err := pool.Query(ctx, `
			SELECT a.id, a.name_kanji, a.name_kana
			FROM derived_actor a
			JOIN derived_video_actor va ON a.id = va.actor_id
			WHERE va.content_id = $1
			ORDER BY va.ordinality
		`, video.ContentID)
		if err != nil {
			recordErr("actors", err)
			return
		}
		defer rows.Close()

		for rows.Next() {
			var a Actor
			if err := rows.Scan(&a.ID, &a.NameKanji, &a.NameKana); err == nil {
				video.Actors = append(video.Actors, a)
			}
		}
	}()

	// Load authors
	wg.Add(1)
	go func() {
		defer wg.Done()
		rows, err := pool.Query(ctx, `
			SELECT a.id, a.name_kanji, a.name_kana
			FROM derived_author a
			JOIN derived_video_author va ON a.id = va.author_id
			WHERE va.content_id = $1
		`, video.ContentID)
		if err != nil {
			recordErr("authors", err)
			return
		}
		defer rows.Close()

		for rows.Next() {
			var a Author
			if err := rows.Scan(&a.ID, &a.NameKanji, &a.NameKana); err == nil {
				video.Authors = append(video.Authors, a)
			}
		}
	}()

	wg.Wait()
	if len(errs) > 0 {
		log.Printf("load related data for %s had errors: %s", video.ContentID, strings.Join(errs, "; "))
	}

	// Supplement missing actress names via Wikidata
	if len(video.Actresses) > 0 {
		supplementActressNames(video.Actresses)
	}
}

// loadRelatedDataBatch loads related data for multiple videos efficiently.

// loadRelatedDataBatch loads related data for multiple videos efficiently.
func loadRelatedDataBatch(ctx context.Context, videos []Video) {
	if len(videos) == 0 {
		return
	}

	// Collect unique IDs
	makerIDs := make(map[int]bool)
	labelIDs := make(map[int]bool)
	seriesIDs := make(map[int]bool)
	contentIDs := make([]string, len(videos))
	videoMap := make(map[string]*Video)

	for i := range videos {
		v := &videos[i]
		contentIDs[i] = v.ContentID
		videoMap[v.ContentID] = v
		if v.MakerID != nil && *v.MakerID > 0 {
			makerIDs[*v.MakerID] = true
		}
		if v.LabelID != nil && *v.LabelID > 0 {
			labelIDs[*v.LabelID] = true
		}
		if v.SeriesID != nil && *v.SeriesID > 0 {
			seriesIDs[*v.SeriesID] = true
		}
	}

	var wg sync.WaitGroup

	// Batch load makers
	if len(makerIDs) > 0 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			ids := mapKeys(makerIDs)
			rows, err := pool.Query(ctx, "SELECT id, name_en, name_ja FROM derived_maker WHERE id = ANY($1)", ids)
			if err != nil {
				return
			}
			defer rows.Close()
			makerMap := make(map[int]Maker)
			for rows.Next() {
				var m Maker
				if rows.Scan(&m.ID, &m.NameEn, &m.NameJa) == nil {
					makerMap[m.ID] = m
				}
			}
			for i := range videos {
				v := &videos[i]
				if v.MakerID != nil {
					if m, ok := makerMap[*v.MakerID]; ok {
						v.Maker = &m
					}
				}
			}
		}()
	}

	// Batch load labels
	if len(labelIDs) > 0 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			ids := mapKeys(labelIDs)
			rows, err := pool.Query(ctx, "SELECT id, name_en, name_ja FROM derived_label WHERE id = ANY($1)", ids)
			if err != nil {
				return
			}
			defer rows.Close()
			labelMap := make(map[int]Label)
			for rows.Next() {
				var l Label
				if rows.Scan(&l.ID, &l.NameEn, &l.NameJa) == nil {
					labelMap[l.ID] = l
				}
			}
			for i := range videos {
				v := &videos[i]
				if v.LabelID != nil {
					if l, ok := labelMap[*v.LabelID]; ok {
						v.Label = &l
					}
				}
			}
		}()
	}

	// Batch load series
	if len(seriesIDs) > 0 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			ids := mapKeys(seriesIDs)
			rows, err := pool.Query(ctx, "SELECT id, name_en, name_ja FROM derived_series WHERE id = ANY($1)", ids)
			if err != nil {
				return
			}
			defer rows.Close()
			seriesMap := make(map[int]Series)
			for rows.Next() {
				var s Series
				if rows.Scan(&s.ID, &s.NameEn, &s.NameJa) == nil {
					seriesMap[s.ID] = s
				}
			}
			for i := range videos {
				v := &videos[i]
				if v.SeriesID != nil {
					if s, ok := seriesMap[*v.SeriesID]; ok {
						v.Series = &s
					}
				}
			}
		}()
	}

	// Batch load actresses
	wg.Add(1)
	go func() {
		defer wg.Done()
		rows, err := pool.Query(ctx, fmt.Sprintf(`
			SELECT va.content_id, a.id, a.name_romaji, a.name_kanji, a.name_kana, %s, va.ordinality
			FROM derived_actress a
			JOIN derived_video_actress va ON a.id = va.actress_id
			%s
			WHERE va.content_id = ANY($1)
			ORDER BY va.content_id, va.ordinality
		`, effectiveActressImageSQL("a", actressAvatarOverrideAlias), actressAvatarOverrideJoinSQL("a", actressAvatarOverrideAlias)), contentIDs)
		if err != nil {
			return
		}
		defer rows.Close()
		for rows.Next() {
			var contentID string
			var a Actress
			if rows.Scan(&contentID, &a.ID, &a.NameRomaji, &a.NameKanji, &a.NameKana, &a.ImageURL, &a.Ordinality) == nil {
				if v, ok := videoMap[contentID]; ok {
					v.Actresses = append(v.Actresses, a)
				}
			}
		}
	}()

	// Batch load categories
	wg.Add(1)
	go func() {
		defer wg.Done()
		rows, err := pool.Query(ctx, `
			SELECT vc.content_id, c.id, c.name_en, c.name_ja
			FROM derived_category c
			JOIN derived_video_category vc ON c.id = vc.category_id
			WHERE vc.content_id = ANY($1)
			ORDER BY vc.content_id, c.name_en
		`, contentIDs)
		if err != nil {
			return
		}
		defer rows.Close()
		for rows.Next() {
			var contentID string
			var cat Category
			if rows.Scan(&contentID, &cat.ID, &cat.NameEn, &cat.NameJa) == nil {
				if v, ok := videoMap[contentID]; ok {
					v.Categories = append(v.Categories, cat)
				}
			}
		}
	}()

	// Batch load directors
	wg.Add(1)
	go func() {
		defer wg.Done()
		rows, err := pool.Query(ctx, `
			SELECT vd.content_id, d.id, d.name_romaji, d.name_kanji, d.name_kana
			FROM derived_director d
			JOIN derived_video_director vd ON d.id = vd.director_id
			WHERE vd.content_id = ANY($1)
		`, contentIDs)
		if err != nil {
			return
		}
		defer rows.Close()
		for rows.Next() {
			var contentID string
			var d Director
			if rows.Scan(&contentID, &d.ID, &d.NameRomaji, &d.NameKanji, &d.NameKana) == nil {
				if v, ok := videoMap[contentID]; ok {
					v.Directors = append(v.Directors, d)
				}
			}
		}
	}()

	// Batch load actors
	wg.Add(1)
	go func() {
		defer wg.Done()
		rows, err := pool.Query(ctx, `
			SELECT va.content_id, a.id, a.name_kanji, a.name_kana
			FROM derived_actor a
			JOIN derived_video_actor va ON a.id = va.actor_id
			WHERE va.content_id = ANY($1)
			ORDER BY va.content_id, va.ordinality
		`, contentIDs)
		if err != nil {
			return
		}
		defer rows.Close()
		for rows.Next() {
			var contentID string
			var a Actor
			if rows.Scan(&contentID, &a.ID, &a.NameKanji, &a.NameKana) == nil {
				if v, ok := videoMap[contentID]; ok {
					v.Actors = append(v.Actors, a)
				}
			}
		}
	}()

	// Batch load authors
	wg.Add(1)
	go func() {
		defer wg.Done()
		rows, err := pool.Query(ctx, `
			SELECT va.content_id, a.id, a.name_kanji, a.name_kana
			FROM derived_author a
			JOIN derived_video_author va ON a.id = va.author_id
			WHERE va.content_id = ANY($1)
		`, contentIDs)
		if err != nil {
			return
		}
		defer rows.Close()
		for rows.Next() {
			var contentID string
			var a Author
			if rows.Scan(&contentID, &a.ID, &a.NameKanji, &a.NameKana) == nil {
				if v, ok := videoMap[contentID]; ok {
					v.Authors = append(v.Authors, a)
				}
			}
		}
	}()

	wg.Wait()

	// Supplement missing actress names via Wikidata
	for _, v := range videos {
		if len(v.Actresses) > 0 {
			supplementActressNames(v.Actresses)
		}
	}
}

func mapKeys(m map[int]bool) []int {
	keys := make([]int, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	return keys
}

func isValidDate(s string) bool {
	if len(s) != 10 {
		return false
	}
	_, err := time.Parse("2006-01-02", s)
	return err == nil
}
