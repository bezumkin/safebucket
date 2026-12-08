package fileversions

import (
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/safebucket/safebucket/internal/database"
	"github.com/safebucket/safebucket/internal/models"
	"github.com/stretchr/testify/require"
	"gorm.io/driver/sqlite"
	"gorm.io/gorm"
)

func TestReplacePendingUpload(t *testing.T) {
	db, err := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{})
	require.NoError(t, err)
	sqlDB, err := db.DB()
	require.NoError(t, err)
	t.Cleanup(func() { _ = sqlDB.Close() })
	database.RunMigrations(sqlDB, database.DialectSQLite)
	database.RegisterCallbacks(db)

	user := models.User{Email: "upload@example.com", ProviderType: models.LocalProviderType,
		ProviderKey: string(models.LocalProviderType), Role: models.RoleUser}
	require.NoError(t, db.Create(&user).Error)
	bucket := models.Bucket{ID: uuid.New(), Name: "test", CreatedBy: user.ID}
	require.NoError(t, db.Create(&bucket).Error)
	manager := Manager{DB: db, FailedUploadCleanupMinutes: 1440}
	body := models.FileUploadBody{Name: "test.bin", Size: 100}
	var file models.File
	var first models.FileVersion
	require.NoError(t, db.Transaction(func(tx *gorm.DB) error {
		var err error
		file, first, _, err = manager.reserve(tx, bucket.ID, body, nil, nil)
		return err
	}))

	err = db.Transaction(func(tx *gorm.DB) error {
		_, _, _, err := manager.reserve(tx, bucket.ID, body, nil, nil)
		return err
	})
	require.Error(t, err)
	var unchanged models.FileVersion
	require.NoError(t, db.First(&unchanged, "id = ?", first.ID).Error)
	require.Equal(t, models.FileStatusUploading, unchanged.Status)

	body.ReplacePending = true
	var next models.FileVersion
	require.NoError(t, db.Transaction(func(tx *gorm.DB) error {
		var replaced []models.FileVersion
		var err error
		_, next, replaced, err = manager.reserve(tx, bucket.ID, body, nil, nil)
		require.Len(t, replaced, 1)
		return err
	}))
	require.NotEqual(t, first.ID, next.ID)
	require.Equal(t, file.ID, next.FileID)
	require.NoError(t, db.First(&unchanged, "id = ?", first.ID).Error)
	require.Equal(t, models.FileStatusDeleting, unchanged.Status)
	require.NotNil(t, unchanged.CleanupAfter)
	require.WithinDuration(t, time.Now().Add(24*time.Hour), *unchanged.CleanupAfter, time.Minute)
}
