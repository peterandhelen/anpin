package repository

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"fmt"
	"io/fs"
	"sort"
	"strings"
)

// historicalMigrationPivot records the live migration history that must remain
// known when future releases are forward-ported from this worktree.
//
// Some early membership migrations were applied to live before their SQL source
// was retained in the current source tree. Those entries are intentionally
// marked sourceUnavailable: they are an upgrade-history anchor, not fresh-install
// migrations. Never synthesize SQL or alter schema_migrations to hide them.
type historicalMigrationPivot struct {
	checksum          string
	sourceUnavailable bool
}

var currentLiveMigrationPivot = map[string]historicalMigrationPivot{
	"145_fix_membership_tiers_schema.sql":           {checksum: "78c72589b04acd1db41cf08926464773a3a1ec09398ae3fa60de08c34ff29019", sourceUnavailable: true},
	"146_add_membership_tier_manual.sql":            {checksum: "da68f56440243fd43c008d33e82b1bead18587392e2ded62e979f20a56d7e59e", sourceUnavailable: true},
	"147_add_user_membership_exempt.sql":            {checksum: "515b7ea4e93e8da152a1cd764d81c14672d0f437e3f3d9d9687701cc5d0aea0e", sourceUnavailable: true},
	"154_clean_membership_compat.sql":               {checksum: "1b850d9726cdd44d2ff3d88901c9f91d9bea8ffd0ff33d31df09ff425cedf711"},
	"177_anpin_membership_tiers.sql":                {checksum: "a2b6db80e761782c9ee07362f363775e49e3ff5e38533525549e0aeab164a852"},
	"178_anpin_membership_tiers_ui_fields.sql":      {checksum: "e339e0532ba1f4f61fb84c8e0c2365e80feb6586e9dcf9dfa053d6342e428c04"},
	"231_membership_tiers_and_user_fields.sql":      {checksum: "d8572e3582dab092ee59e5e6dc4605fc1ffd8ee250898524eefd3ffea20a01bb"},
	"232_membership_tiers_display_columns.sql":      {checksum: "52b8392137440cae231aec7f5bc073db5ac4bca236a8c609770ddc1b0d24a288"},
	"233_membership_live_schema_reconcile.sql":      {checksum: "5bc9338d325a5c94d1ac7df10e4214f0f97b38616c7d2ae3223b0533762631c2"},
	"234_membership_default_tiers_reconcile.sql":    {checksum: "c0e2412b8957dfc7e69adc6605881b3988e2d833819adc8c66a50683684d8374"},
	"238_anpin_membership_tiers.sql":                {checksum: "ff33b81f97fc496de5bddf77511b34fb0b778f4b7d054be65fabea3deda68061"},
	"239_anpin_membership_tier_display_fields.sql":  {checksum: "82ac8079ba677df9fc59141ee93b2ba0ac79b638077c2911f51064b28ca34578"},
	"239_anpin_membership_tiers.sql":                {checksum: "076929f78ea89f38ea4316edea63452e216de016b4c79843b831b61b02340242"},
	"240_anpin_membership_tier_display_fields.sql":  {checksum: "82ac8079ba677df9fc59141ee93b2ba0ac79b638077c2911f51064b28ca34578"},
	"241_anpin_membership_default_tiers.sql":        {checksum: "5f4504266a0a1dbd0c06d0b45a4c10683ca7da01e31b74f57316b0a9c857094a"},
	"242_reconcile_groups_subscription_columns.sql": {checksum: "d48d2e40bc89a7706191bca71acb547380c46384509f2bb7ae8cff75193fdb96"},
	"243_reconcile_security_secrets_key_unique.sql": {checksum: "8b8b6ebac53b9181c6ebaf09551c8485f0f8cd7cd1d3b0c2ecf5fc0d424932e1"},
}

// validateHistoricalMigrationPivot makes the current worktree self-describing.
// Known historical-only entries may be absent; every retained source file must
// still match the checksum recorded at the pivot. This prevents future official
// forward-ports from silently changing the membership migration anchor.
func validateHistoricalMigrationPivot(fsys fs.FS) error {
	return validateHistoricalMigrationPivotMode(fsys, false)
}

func validateHistoricalMigrationPivotMode(fsys fs.FS, requireRetainedFiles bool) error {
	for name, expected := range currentLiveMigrationPivot {
		content, err := fs.ReadFile(fsys, name)
		if err != nil {
			if expected.sourceUnavailable || !requireRetainedFiles {
				continue
			}
			return fmt.Errorf("historical migration pivot missing retained file %s: %w", name, err)
		}
		sum := sha256.Sum256([]byte(strings.TrimSpace(string(content))))
		actual := hex.EncodeToString(sum[:])
		if actual != expected.checksum {
			return fmt.Errorf("historical migration pivot checksum mismatch for %s (expected=%s actual=%s)", name, expected.checksum, actual)
		}
	}
	return nil
}

func validateHistoricalMigrationPivotForFS(fsys fs.FS) error {
	entries, err := fs.Glob(fsys, "*.sql")
	if err != nil {
		return fmt.Errorf("list migrations for historical pivot: %w", err)
	}
	for _, name := range entries {
		if _, known := currentLiveMigrationPivot[name]; known {
			return validateHistoricalMigrationPivotMode(fsys, true)
		}
	}
	// Focused runner tests use synthetic filesystems that do not model a release.
	return nil
}

// validateHistoricalOnlyMigrationRows verifies historical-only rows when they
// exist in an upgraded database. Fresh databases legitimately have no such
// rows because later additive migrations provide the current schema.
type migrationRowQuerier interface {
	QueryRowContext(context.Context, string, ...any) *sql.Row
}

type migrationRowsQuerier interface {
	QueryContext(context.Context, string, ...any) (*sql.Rows, error)
}

// validateMigrationLedgerRows rejects rows which are not represented by either
// the embedded migration set or an explicitly anchored historical pivot. A
// filename-only scan misses stale/unknown rows that no longer have a source
// file, allowing an unreviewed ledger entry to survive a release.
func validateMigrationLedgerRows(ctx context.Context, db migrationRowsQuerier, fsys fs.FS) error {
	files, err := fs.Glob(fsys, "*.sql")
	if err != nil {
		return fmt.Errorf("list migrations for ledger validation: %w", err)
	}
	known := make(map[string]struct{}, len(files)+len(currentLiveMigrationPivot))
	for _, name := range files {
		known[name] = struct{}{}
	}
	for name := range currentLiveMigrationPivot {
		known[name] = struct{}{}
	}
	rows, err := db.QueryContext(ctx, "SELECT filename, checksum FROM schema_migrations")
	if err != nil {
		return fmt.Errorf("read migration ledger: %w", err)
	}
	defer rows.Close()
	for rows.Next() {
		var name, checksum string
		if err := rows.Scan(&name, &checksum); err != nil {
			return fmt.Errorf("scan migration ledger: %w", err)
		}
		if _, ok := known[name]; !ok {
			return fmt.Errorf("unknown migration ledger row %s (checksum=%s)", name, checksum)
		}
	}
	if err := rows.Err(); err != nil {
		return fmt.Errorf("iterate migration ledger: %w", err)
	}
	return nil
}

func validateHistoricalOnlyMigrationRows(ctx context.Context, db migrationRowQuerier) error {
	names := make([]string, 0, len(currentLiveMigrationPivot))
	for name, expected := range currentLiveMigrationPivot {
		if expected.sourceUnavailable {
			names = append(names, name)
		}
	}
	sort.Strings(names)

	for _, name := range names {
		expected := currentLiveMigrationPivot[name]
		var actual string
		err := db.QueryRowContext(ctx, "SELECT checksum FROM schema_migrations WHERE filename = $1", name).Scan(&actual)
		if err == sql.ErrNoRows {
			continue
		}
		if err != nil {
			return fmt.Errorf("read historical-only migration %s: %w", name, err)
		}
		if actual != expected.checksum {
			return fmt.Errorf("historical-only migration %s checksum mismatch (expected=%s actual=%s)", name, expected.checksum, actual)
		}
	}
	return nil
}
