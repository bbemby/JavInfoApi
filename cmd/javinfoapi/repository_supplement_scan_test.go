package main

import (
	"fmt"
	"testing"
	"time"
)

type fakeResolvedVideoRow struct {
	values []any
}

func (r fakeResolvedVideoRow) Scan(dest ...any) error {
	if len(dest) != len(r.values) {
		return fmt.Errorf("scan dest count = %d, want %d", len(dest), len(r.values))
	}
	for i := range dest {
		switch target := dest[i].(type) {
		case *string:
			*target = r.values[i].(string)
		case **string:
			if r.values[i] == nil {
				*target = nil
			} else {
				v := r.values[i].(string)
				*target = &v
			}
		case **int:
			if r.values[i] == nil {
				*target = nil
			} else {
				v := r.values[i].(int)
				*target = &v
			}
		case **float64:
			if r.values[i] == nil {
				*target = nil
			} else {
				v := r.values[i].(float64)
				*target = &v
			}
		case *interface{}:
			*target = r.values[i]
		default:
			return fmt.Errorf("unsupported scan target %T", dest[i])
		}
	}
	return nil
}

func TestScanResolvedVideoRowIncludesFullAndThumbCovers(t *testing.T) {
	dvdID := "UMD-1010"
	canonical := "UMD1010"
	title := "detail title"
	service := "supplement"
	row := fakeResolvedVideoRow{values: []any{
		"supp:1",
		nil,
		dvdID,
		canonical,
		nil,
		title,
		120,
		time.Date(2026, 7, 8, 0, 0, 0, 0, time.UTC),
		"https://pics.dmm.co.jp/mono/movie/adult/125umd1010/125umd1010ps.jpg",
		"https://pics.dmm.co.jp/mono/movie/adult/125umd1010/125umd1010pl.jpg",
		"detail summary",
		4.5,
		"mgstage",
		service,
		"supplement",
	}}

	got, err := scanResolvedVideoRow(row)
	if err != nil {
		t.Fatalf("scanResolvedVideoRow returned error: %v", err)
	}
	if got.ContentID != "supp:1" || got.ResolvedID != "supp:1" {
		t.Fatalf("identity = content_id:%q resolved_id:%q", got.ContentID, got.ResolvedID)
	}
	if got.JacketThumbURL == nil || *got.JacketThumbURL != "https://pics.dmm.co.jp/mono/movie/adult/125umd1010/125umd1010ps.jpg" {
		t.Fatalf("thumb = %+v", got.JacketThumbURL)
	}
	if got.JacketFullURL == nil || *got.JacketFullURL != "https://pics.dmm.co.jp/mono/movie/adult/125umd1010/125umd1010pl.jpg" {
		t.Fatalf("full = %+v", got.JacketFullURL)
	}
	if got.Summary == nil || *got.Summary != "detail summary" {
		t.Fatalf("summary = %+v", got.Summary)
	}
	if got.Score == nil || *got.Score != 4.5 {
		t.Fatalf("score = %+v", got.Score)
	}
	if got.MetaProvider == nil || *got.MetaProvider != "mgstage" {
		t.Fatalf("meta provider = %+v", got.MetaProvider)
	}
}
