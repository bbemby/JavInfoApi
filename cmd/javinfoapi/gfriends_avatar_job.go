package main

import (
	"context"
	"errors"
	"log"
	"net/http"
	"time"

	"github.com/gin-gonic/gin"
)

const (
	gfriendsSourceName        = "gfriends"
	gfriendsAvatarSyncJobType = "actress_avatar_sync"
	gfriendsAvatarSyncJobKey  = "gfriends-avatar-sync"
)

var runGfriendsAvatarSyncJob = runGfriendsAvatarSyncSupplementJob

func createGfriendsAvatarSyncJob(c *gin.Context) {
	ctx, cancel := context.WithTimeout(c.Request.Context(), 10*time.Second)
	defer cancel()

	repo := newSupplementRepository(pool)
	job, existing, err := repo.CreateGfriendsAvatarSyncJob(ctx)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
		return
	}
	if shouldStartSupplementJob(job, existing) {
		notifySupplementJobWorkers()
	}
	c.JSON(http.StatusAccepted, SupplementJobStartResult{JobID: job.ID, Status: job.Status, Existing: existing})
}

func runGfriendsAvatarSyncSupplementJob(parentCtx context.Context, jobID int64) {
	ctx, cancel := context.WithTimeout(parentCtx, 30*time.Minute)
	defer cancel()

	repo := newSupplementRepository(pool)

	// Skip the whole job when the gfriends source hasn't moved since the last
	// successful sync — avoids re-downloading + re-verifying every avatar on a
	// plain redeploy. A fresh import empties the overrides table, so this is nil
	// then and the sync runs in full.
	previousTimestamp, tsErr := lastSyncedGfriendsTimestamp(ctx, pool)
	if tsErr != nil {
		log.Printf("gfriends avatar sync: could not read last timestamp, running full sync: %v", tsErr)
		previousTimestamp = nil
	}

	syncResult, writtenOverrides, err := syncGfriendsAvatarOverrides(ctx, pool, gfriendsSyncOptions{
		Apply:             true,
		ReplaceExisting:   true,
		ConflictPolicy:    gfriendsConflictPolicyInputer,
		PreviousTimestamp: previousTimestamp,
	})
	if err != nil {
		if isSupplementJobShutdownCancellation(parentCtx, err) {
			_ = deferInterruptedSupplementJob(repo, jobID)
			return
		}
		_ = markSupplementJobFailed(repo, jobID, err)
		return
	}

	if syncResult.Skipped {
		log.Printf("gfriends avatar sync: source unchanged (timestamp %v), skipping", previousTimestamp)
		if err := markGfriendsAvatarSyncJobSucceeded(repo, jobID, syncResult, writtenOverrides, actressAvatarHealthResult{}); err != nil && !errors.Is(err, context.Canceled) {
			_ = markSupplementJobFailed(repo, jobID, err)
		}
		return
	}

	healthResult, err := verifyAndWriteActressAvatarHealth(ctx, pool, actressAvatarHealthOptions{
		Apply:       true,
		Concurrency: 16,
	})
	if err != nil {
		if isSupplementJobShutdownCancellation(parentCtx, err) {
			_ = deferInterruptedSupplementJob(repo, jobID)
			return
		}
		_ = markSupplementJobFailed(repo, jobID, err)
		return
	}

	if err := markGfriendsAvatarSyncJobSucceeded(repo, jobID, syncResult, writtenOverrides, healthResult); err != nil && !errors.Is(err, context.Canceled) {
		_ = markSupplementJobFailed(repo, jobID, err)
	}
}

func markGfriendsAvatarSyncJobSucceeded(repo *supplementRepository, jobID int64, syncResult gfriendsSyncResult, writtenOverrides int, healthResult actressAvatarHealthResult) error {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	return repo.MarkGfriendsAvatarSyncJobSucceeded(ctx, jobID, len(syncResult.Overrides), writtenOverrides, healthResult.Written, healthResult.StatusCounts[actressAvatarHealthValid])
}
