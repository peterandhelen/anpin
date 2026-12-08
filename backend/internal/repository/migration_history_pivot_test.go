package repository

import (
	"context"
	"sort"
	"testing"
	"testing/fstest"

	"github.com/DATA-DOG/go-sqlmock"
	"github.com/Wei-Shaw/sub2api/migrations"
	"github.com/stretchr/testify/require"
)

func TestValidateHistoricalMigrationPivot_AllowsUnavailableHistoricalSQL(t *testing.T) {
	fsys := fstest.MapFS{}
	require.NoError(t, validateHistoricalMigrationPivot(fsys))
}

func TestValidateHistoricalMigrationPivot_RejectsChangedRetainedSQL(t *testing.T) {
	fsys := fstest.MapFS{
		"154_clean_membership_compat.sql": &fstest.MapFile{Data: []byte("not the retained migration")},
	}
	err := validateHistoricalMigrationPivot(fsys)
	require.Error(t, err)
	require.Contains(t, err.Error(), "154_clean_membership_compat.sql")
	require.Contains(t, err.Error(), "checksum mismatch")
}

func TestValidateHistoricalMigrationPivot_StrictModeRejectsMissingRetainedSQL(t *testing.T) {
	err := validateHistoricalMigrationPivotMode(fstest.MapFS{}, true)
	require.Error(t, err)
	require.Contains(t, err.Error(), "retained file")
}

func TestValidateHistoricalMigrationPivotForFS_FailsClosedOnPartialPivot(t *testing.T) {
	fsys := fstest.MapFS{
		"154_clean_membership_compat.sql": &fstest.MapFile{Data: []byte("partial release")},
	}
	err := validateHistoricalMigrationPivotForFS(fsys)
	require.Error(t, err)
	require.Contains(t, err.Error(), "historical migration pivot")
}

func TestValidateHistoricalMigrationPivotForFS_AllowsUnrelatedSyntheticFS(t *testing.T) {
	fsys := fstest.MapFS{
		"001_test.sql": &fstest.MapFile{Data: []byte("SELECT 1")},
	}
	require.NoError(t, validateHistoricalMigrationPivotForFS(fsys))
}

func TestValidateHistoricalMigrationPivot_CandidateEmbeddedMigrationsMatch(t *testing.T) {
	require.NoError(t, validateHistoricalMigrationPivotMode(migrations.FS, true))
}

func historicalOnlyNames() []string {
	names := make([]string, 0, len(currentLiveMigrationPivot))
	for name, item := range currentLiveMigrationPivot {
		if item.sourceUnavailable {
			names = append(names, name)
		}
	}
	sort.Strings(names)
	return names
}

func TestValidateHistoricalOnlyMigrationRows_AllowsFreshDatabase(t *testing.T) {
	db, mock, err := sqlmock.New()
	require.NoError(t, err)
	defer db.Close()

	for _, name := range historicalOnlyNames() {
		mock.ExpectQuery("SELECT checksum FROM schema_migrations WHERE filename = \\$1").
			WithArgs(name).
			WillReturnRows(sqlmock.NewRows([]string{"checksum"}))
	}

	require.NoError(t, validateHistoricalOnlyMigrationRows(context.Background(), db))
	require.NoError(t, mock.ExpectationsWereMet())
}

func TestValidateHistoricalOnlyMigrationRows_AcceptsAnchoredChecksums(t *testing.T) {
	db, mock, err := sqlmock.New()
	require.NoError(t, err)
	defer db.Close()

	for _, name := range historicalOnlyNames() {
		item := currentLiveMigrationPivot[name]
		mock.ExpectQuery("SELECT checksum FROM schema_migrations WHERE filename = \\$1").
			WithArgs(name).
			WillReturnRows(sqlmock.NewRows([]string{"checksum"}).AddRow(item.checksum))
	}

	require.NoError(t, validateHistoricalOnlyMigrationRows(context.Background(), db))
	require.NoError(t, mock.ExpectationsWereMet())
}

func TestValidateHistoricalOnlyMigrationRows_RejectsUnexpectedChecksum(t *testing.T) {
	original := currentLiveMigrationPivot
	currentLiveMigrationPivot = map[string]historicalMigrationPivot{
		"145_fix_membership_tiers_schema.sql": {checksum: original["145_fix_membership_tiers_schema.sql"].checksum, sourceUnavailable: true},
	}
	defer func() { currentLiveMigrationPivot = original }()

	db, mock, err := sqlmock.New()
	require.NoError(t, err)
	defer db.Close()
	mock.ExpectQuery("SELECT checksum FROM schema_migrations WHERE filename = \\$1").
		WithArgs("145_fix_membership_tiers_schema.sql").
		WillReturnRows(sqlmock.NewRows([]string{"checksum"}).AddRow("wrong-checksum"))

	err = validateHistoricalOnlyMigrationRows(context.Background(), db)
	require.Error(t, err)
	require.Contains(t, err.Error(), "145_fix_membership_tiers_schema.sql")
	require.Contains(t, err.Error(), "checksum mismatch")
	require.NoError(t, mock.ExpectationsWereMet())
}

func TestApplyMigrationsFS_ReleaseRejectsUnknownLedgerBeforeMigration(t *testing.T) {
	db, mock, err := sqlmock.New()
	require.NoError(t, err)
	defer db.Close()
	db.SetMaxOpenConns(1)

	mock.ExpectQuery("SELECT pg_try_advisory_lock").WithArgs(migrationsAdvisoryLockID).
		WillReturnRows(sqlmock.NewRows([]string{"locked"}).AddRow(true))
	mock.ExpectExec("CREATE TABLE IF NOT EXISTS schema_migrations").WillReturnResult(sqlmock.NewResult(0, 0))
	for _, name := range historicalOnlyNames() {
		mock.ExpectQuery("SELECT checksum FROM schema_migrations WHERE filename = \\$1").WithArgs(name).
			WillReturnRows(sqlmock.NewRows([]string{"checksum"}).AddRow(currentLiveMigrationPivot[name].checksum))
	}
	mock.ExpectQuery("SELECT filename, checksum FROM schema_migrations").
		WillReturnRows(sqlmock.NewRows([]string{"filename", "checksum"}).AddRow("999_unreviewed.sql", "unknown"))
	mock.ExpectExec("SELECT pg_advisory_unlock").WithArgs(migrationsAdvisoryLockID).
		WillReturnResult(sqlmock.NewResult(0, 1))

	// Use the real release FS: this must reach ledger validation before Atlas
	// alignment or any migration execution, and release the pinned session lock.
	err = applyMigrationsFS(context.Background(), db, migrations.FS)
	require.ErrorContains(t, err, "unknown migration ledger row 999_unreviewed.sql")
	require.NoError(t, mock.ExpectationsWereMet())
}

func TestApplyMigrationsFS_SyntheticFSDoesNotScanReleaseLedger(t *testing.T) {
	db, mock, err := sqlmock.New()
	require.NoError(t, err)
	defer db.Close()
	db.SetMaxOpenConns(1)
	prepareMigrationsBootstrapExpectations(mock)
	mock.ExpectExec("SELECT pg_advisory_unlock").WithArgs(migrationsAdvisoryLockID).
		WillReturnResult(sqlmock.NewResult(0, 1))
	// No ledger query is expected; sqlmock fails on any accidental release scan.
	require.NoError(t, applyMigrationsFS(context.Background(), db, fstest.MapFS{
		"001_test.sql": &fstest.MapFile{Data: []byte(" ")},
	}))
	require.NoError(t, mock.ExpectationsWereMet())
}

func TestValidateMigrationLedgerRowsRejectsUnknownFilename(t *testing.T) {
	db, mock, err := sqlmock.New()
	require.NoError(t, err)
	defer db.Close()
	mock.ExpectQuery("SELECT filename, checksum FROM schema_migrations").
		WillReturnRows(sqlmock.NewRows([]string{"filename", "checksum"}).
			AddRow("145_fix_membership_tiers_schema.sql", currentLiveMigrationPivot["145_fix_membership_tiers_schema.sql"].checksum).
			AddRow("999_unreviewed.sql", "unknown"))

	err = validateMigrationLedgerRows(context.Background(), db, fstest.MapFS{
		"307_current.sql": &fstest.MapFile{Data: []byte("SELECT 1")},
	})
	require.Error(t, err)
	require.Contains(t, err.Error(), "999_unreviewed.sql")
	require.Contains(t, err.Error(), "unknown migration ledger row")
	require.NoError(t, mock.ExpectationsWereMet())
}

func TestValidateMigrationLedgerRowsAllowsHistoricalPivotAndEmbeddedFile(t *testing.T) {
	db, mock, err := sqlmock.New()
	require.NoError(t, err)
	defer db.Close()
	mock.ExpectQuery("SELECT filename, checksum FROM schema_migrations").
		WillReturnRows(sqlmock.NewRows([]string{"filename", "checksum"}).
			AddRow("145_fix_membership_tiers_schema.sql", currentLiveMigrationPivot["145_fix_membership_tiers_schema.sql"].checksum).
			AddRow("307_current.sql", "current"))

	require.NoError(t, validateMigrationLedgerRows(context.Background(), db, fstest.MapFS{
		"307_current.sql": &fstest.MapFile{Data: []byte("SELECT 1")},
	}))
	require.NoError(t, mock.ExpectationsWereMet())
}
