package main

import (
	"context"
	"fmt"
	"io"
	"mime"
	"net/http"
	"os"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
)

const (
	actressAvatarHealthValid   = "valid"
	actressAvatarHealthInvalid = "invalid"
	actressAvatarHealthError   = "error"

	dmmActressAvatarBaseURL = "https://awsimgsrc.dmm.co.jp/pics_dig/mono/actjpgs/"
	dmmImageBaseURL         = "https://awsimgsrc.dmm.co.jp/"
)

type actressAvatarHealthOptions struct {
	Apply       bool
	RecheckAll  bool
	Limit       int
	Concurrency int
	Output      io.Writer
	HTTPClient  *http.Client
}

type actressAvatarHealthCandidate struct {
	ActressID int
	ImageURL  string
	CheckURL  string
}

type actressAvatarHealthCheck struct {
	Status        string
	HTTPStatus    *int
	ContentType   string
	ContentLength *int64
	Error         string
}

type actressAvatarHealthRecord struct {
	actressAvatarHealthCandidate
	actressAvatarHealthCheck
}

type actressAvatarHealthResult struct {
	TotalCandidates int
	Checked         int
	Written         int
	StatusCounts    map[string]int
	Records         []actressAvatarHealthRecord
}

func resolveActressAvatarCheckURL(raw string) string {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return ""
	}
	lower := strings.ToLower(trimmed)
	if strings.HasPrefix(lower, "http://") || strings.HasPrefix(lower, "https://") {
		return trimmed
	}

	path := strings.TrimLeft(trimmed, "/")
	switch {
	case strings.HasPrefix(path, "pics_dig/"):
		return dmmImageBaseURL + path
	case strings.HasPrefix(path, "mono/actjpgs/"):
		return dmmImageBaseURL + "pics_dig/" + path
	default:
		return dmmActressAvatarBaseURL + path
	}
}

func checkActressAvatarHealth(ctx context.Context, checkURL string, client *http.Client) actressAvatarHealthCheck {
	checkURL = strings.TrimSpace(checkURL)
	if checkURL == "" {
		return actressAvatarHealthCheck{Status: actressAvatarHealthInvalid, Error: "empty check_url"}
	}
	if client == nil {
		client = &http.Client{Timeout: 15 * time.Second}
	}

	head, err := doActressAvatarHealthRequest(ctx, client, http.MethodHead, checkURL)
	if err != nil {
		return actressAvatarHealthCheck{Status: actressAvatarHealthError, Error: err.Error()}
	}
	if shouldFallbackAvatarHealthGET(head) {
		get, err := doActressAvatarHealthRequest(ctx, client, http.MethodGet, checkURL)
		if err != nil {
			return actressAvatarHealthCheck{Status: actressAvatarHealthError, Error: err.Error()}
		}
		return evaluateActressAvatarHealthResponse(get)
	}
	if head.StatusCode >= 200 && head.StatusCode < 300 && isActressAvatarImageContentType(head.ContentType) && head.ContentLength == nil {
		get, err := doActressAvatarHealthRequest(ctx, client, http.MethodGet, checkURL)
		if err != nil {
			return actressAvatarHealthCheck{Status: actressAvatarHealthError, Error: err.Error()}
		}
		return evaluateActressAvatarHealthResponse(get)
	}
	result := evaluateActressAvatarHealthResponse(head)
	return result
}

type avatarHealthHTTPResult struct {
	StatusCode    int
	ContentType   string
	ContentLength *int64
	BodyBytes     int
}

func doActressAvatarHealthRequest(ctx context.Context, client *http.Client, method string, checkURL string) (avatarHealthHTTPResult, error) {
	req, err := http.NewRequestWithContext(ctx, method, checkURL, nil)
	if err != nil {
		return avatarHealthHTTPResult{}, err
	}
	req.Header.Set("User-Agent", "JavInfoApi/actress-avatar-health")
	if method == http.MethodGet {
		req.Header.Set("Range", "bytes=0-0")
	}

	resp, err := client.Do(req)
	if err != nil {
		return avatarHealthHTTPResult{}, err
	}
	defer resp.Body.Close()

	result := avatarHealthHTTPResult{
		StatusCode:  resp.StatusCode,
		ContentType: resp.Header.Get("Content-Type"),
	}
	if resp.ContentLength >= 0 {
		length := resp.ContentLength
		result.ContentLength = &length
	}
	if method == http.MethodGet {
		limited := io.LimitReader(resp.Body, 1)
		body, err := io.ReadAll(limited)
		if err != nil {
			return avatarHealthHTTPResult{}, err
		}
		result.BodyBytes = len(body)
		if result.ContentLength == nil && len(body) > 0 {
			length := int64(len(body))
			result.ContentLength = &length
		}
	}
	return result, nil
}

func shouldFallbackAvatarHealthGET(result avatarHealthHTTPResult) bool {
	switch result.StatusCode {
	case http.StatusMethodNotAllowed, http.StatusForbidden, http.StatusNotImplemented:
		return true
	default:
		return result.StatusCode >= 500
	}
}

func evaluateActressAvatarHealthResponse(result avatarHealthHTTPResult) actressAvatarHealthCheck {
	httpStatus := result.StatusCode
	contentType := strings.TrimSpace(result.ContentType)
	contentLength := result.ContentLength
	check := actressAvatarHealthCheck{
		HTTPStatus:    &httpStatus,
		ContentType:   contentType,
		ContentLength: contentLength,
	}

	if result.StatusCode < 200 || result.StatusCode >= 300 {
		check.Status = actressAvatarHealthInvalid
		check.Error = fmt.Sprintf("http status %d", result.StatusCode)
		return check
	}
	if !isActressAvatarImageContentType(contentType) {
		check.Status = actressAvatarHealthInvalid
		check.Error = "content-type is not image"
		return check
	}
	if contentLength != nil && *contentLength <= 0 {
		check.Status = actressAvatarHealthInvalid
		check.Error = "empty image"
		return check
	}
	if contentLength == nil && result.BodyBytes == 0 {
		check.Status = actressAvatarHealthInvalid
		check.Error = "empty image"
		return check
	}

	check.Status = actressAvatarHealthValid
	return check
}

func isActressAvatarImageContentType(contentType string) bool {
	contentType = strings.TrimSpace(contentType)
	mediaType, _, err := mime.ParseMediaType(contentType)
	if err != nil {
		mediaType = strings.TrimSpace(strings.Split(contentType, ";")[0])
	}
	return strings.HasPrefix(strings.ToLower(mediaType), "image/")
}

func runActressAvatarHealthVerification(ctx context.Context, cfg Config, opts actressAvatarHealthOptions) error {
	output := opts.Output
	if output == nil {
		output = os.Stdout
	}
	if opts.Concurrency <= 0 {
		opts.Concurrency = 16
	}
	if opts.HTTPClient == nil {
		opts.HTTPClient = &http.Client{Timeout: 15 * time.Second}
	}

	dbPool, err := initDB(cfg)
	if err != nil {
		return err
	}
	defer dbPool.Close()

	result, err := verifyAndWriteActressAvatarHealth(ctx, dbPool, opts)
	if err != nil {
		return err
	}
	if !opts.Apply {
		fmt.Fprintln(output, "dry-run: no database changes were written")
	}
	printActressAvatarHealthSummary(output, result, opts)
	return nil
}

func verifyAndWriteActressAvatarHealth(ctx context.Context, dbPool *pgxpool.Pool, opts actressAvatarHealthOptions) (actressAvatarHealthResult, error) {
	if opts.Concurrency <= 0 {
		opts.Concurrency = 16
	}
	if opts.HTTPClient == nil {
		opts.HTTPClient = &http.Client{Timeout: 15 * time.Second}
	}

	candidates, err := fetchActressAvatarHealthCandidates(ctx, dbPool, opts)
	if err != nil {
		return actressAvatarHealthResult{}, err
	}
	result := verifyActressAvatarHealthCandidates(ctx, candidates, opts)
	if opts.Apply {
		written, err := writeActressAvatarHealthRecords(ctx, dbPool, result.Records)
		if err != nil {
			return result, err
		}
		result.Written = written
	}
	return result, nil
}

func fetchActressAvatarHealthCandidates(ctx context.Context, pool *pgxpool.Pool, opts actressAvatarHealthOptions) ([]actressAvatarHealthCandidate, error) {
	effectiveImage := effectiveActressImageSQL("a", actressAvatarOverrideAlias)
	where := fmt.Sprintf("WHERE NULLIF(BTRIM(%s), '') IS NOT NULL", effectiveImage)
	if !opts.RecheckAll {
		where += fmt.Sprintf(" AND (avatar_health.actress_id IS NULL OR avatar_health.image_url IS DISTINCT FROM %s)", effectiveImage)
	}
	limitClause := ""
	args := []interface{}{}
	if opts.Limit > 0 {
		limitClause = "LIMIT $1"
		args = append(args, opts.Limit)
	}

	rows, err := pool.Query(ctx, fmt.Sprintf(`
		SELECT a.id, %s AS image_url
		FROM derived_actress a
		%s
		LEFT JOIN actress_avatar_health avatar_health ON avatar_health.actress_id = a.id
		%s
		ORDER BY a.id
		%s
	`, effectiveImage, actressAvatarOverrideJoinSQL("a", actressAvatarOverrideAlias), where, limitClause), args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	candidates := []actressAvatarHealthCandidate{}
	for rows.Next() {
		var candidate actressAvatarHealthCandidate
		if err := rows.Scan(&candidate.ActressID, &candidate.ImageURL); err != nil {
			return nil, err
		}
		candidate.CheckURL = resolveActressAvatarCheckURL(candidate.ImageURL)
		if candidate.CheckURL != "" {
			candidates = append(candidates, candidate)
		}
	}
	return candidates, rows.Err()
}

func verifyActressAvatarHealthCandidates(ctx context.Context, candidates []actressAvatarHealthCandidate, opts actressAvatarHealthOptions) actressAvatarHealthResult {
	concurrency := opts.Concurrency
	if concurrency <= 0 {
		concurrency = 16
	}
	client := opts.HTTPClient
	if client == nil {
		client = &http.Client{Timeout: 15 * time.Second}
	}
	result := actressAvatarHealthResult{
		TotalCandidates: len(candidates),
		StatusCounts:    map[string]int{},
		Records:         make([]actressAvatarHealthRecord, 0, len(candidates)),
	}

	jobs := make(chan actressAvatarHealthCandidate)
	records := make(chan actressAvatarHealthRecord)
	var wg sync.WaitGroup
	for i := 0; i < concurrency; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for candidate := range jobs {
				record := actressAvatarHealthRecord{actressAvatarHealthCandidate: candidate}
				record.actressAvatarHealthCheck = checkActressAvatarHealth(ctx, candidate.CheckURL, client)
				records <- record
			}
		}()
	}
	go func() {
	sendLoop:
		for _, candidate := range candidates {
			select {
			case <-ctx.Done():
				break sendLoop
			case jobs <- candidate:
			}
		}
		close(jobs)
		wg.Wait()
		close(records)
	}()

	for record := range records {
		result.Checked++
		result.StatusCounts[record.Status]++
		result.Records = append(result.Records, record)
	}
	sort.Slice(result.Records, func(i, j int) bool {
		return result.Records[i].ActressID < result.Records[j].ActressID
	})
	return result
}

func writeActressAvatarHealthRecords(ctx context.Context, pool *pgxpool.Pool, records []actressAvatarHealthRecord) (int, error) {
	tx, err := pool.Begin(ctx)
	if err != nil {
		return 0, err
	}
	defer tx.Rollback(ctx)

	written := 0
	for _, record := range records {
		_, err := tx.Exec(ctx, `
			INSERT INTO actress_avatar_health (
				actress_id, image_url, check_url, status, http_status,
				content_type, content_length, error, checked_at, updated_at
			)
			VALUES ($1, $2, $3, $4, $5, $6, $7, $8, NOW(), NOW())
			ON CONFLICT (actress_id) DO UPDATE SET
				image_url = EXCLUDED.image_url,
				check_url = EXCLUDED.check_url,
				status = EXCLUDED.status,
				http_status = EXCLUDED.http_status,
				content_type = EXCLUDED.content_type,
				content_length = EXCLUDED.content_length,
				error = EXCLUDED.error,
				checked_at = NOW(),
				updated_at = NOW()
		`,
			record.ActressID,
			record.ImageURL,
			record.CheckURL,
			record.Status,
			nullableInt(record.HTTPStatus),
			nullableString(record.ContentType),
			nullableInt64(record.ContentLength),
			nullableString(record.Error),
		)
		if err != nil {
			return written, err
		}
		written++
	}
	return written, tx.Commit(ctx)
}

func printActressAvatarHealthSummary(output io.Writer, result actressAvatarHealthResult, opts actressAvatarHealthOptions) {
	fmt.Fprintf(output, "candidates=%d\n", result.TotalCandidates)
	fmt.Fprintf(output, "checked=%d\n", result.Checked)
	fmt.Fprintf(output, "applied=%t\n", opts.Apply)
	fmt.Fprintf(output, "written=%d\n", result.Written)
	keys := make([]string, 0, len(result.StatusCounts))
	for key := range result.StatusCounts {
		keys = append(keys, key)
	}
	sort.Strings(keys)
	for _, key := range keys {
		fmt.Fprintf(output, "status_%s=%d\n", key, result.StatusCounts[key])
	}
	limit := 20
	if len(result.Records) < limit {
		limit = len(result.Records)
	}
	for i := 0; i < limit; i++ {
		record := result.Records[i]
		httpStatus := ""
		if record.HTTPStatus != nil {
			httpStatus = strconv.Itoa(*record.HTTPStatus)
		}
		fmt.Fprintf(
			output,
			"avatar_health\t%d\t%s\t%s\t%s\t%s\n",
			record.ActressID,
			record.Status,
			httpStatus,
			record.ContentType,
			record.CheckURL,
		)
	}
}

func nullableInt(value *int) interface{} {
	if value == nil {
		return nil
	}
	return *value
}

func nullableInt64(value *int64) interface{} {
	if value == nil {
		return nil
	}
	return *value
}

func nullableString(value string) interface{} {
	if strings.TrimSpace(value) == "" {
		return nil
	}
	return value
}
