package store

import (
	"context"
	"fmt"
)

const (
	// applicationNameLengthVersion is the migration that widens the
	// application name limit from 255 to 256 characters.
	applicationNameLengthVersion uint = 10
	// legacyApplicationNameMaxLength is the longest application name
	// accepted before migration 0010.
	legacyApplicationNameMaxLength = 255

	countApplicationNamesOverLegacyLimitSQL = `SELECT COUNT(*) FROM applications WHERE length(name) > 255`
)

type applicationNameCountFunc func(context.Context) (int64, error)

// preflightApplicationNameRollback refuses a rollback that would cross below
// migration 0010 while applications hold names longer than the restored
// 255-character limit. The SQL down migration remains a backstop, but
// golang-migrate marks the schema dirty when a migration fails, so checking
// before m.Steps leaves the version clean and the rows intact.
func preflightApplicationNameRollback(ctx context.Context, currentVersion uint, steps int, countLongNames applicationNameCountFunc) error {
	if currentVersion < applicationNameLengthVersion {
		return nil
	}
	if int64(currentVersion)-int64(steps) >= int64(applicationNameLengthVersion) {
		return nil
	}

	count, err := countLongNames(ctx)
	if err != nil {
		return fmt.Errorf("checking application names before migration rollback: %w", err)
	}
	if count > 0 {
		return fmt.Errorf(
			"cannot roll back below schema version %d: %d application(s) have names longer than %d characters; shorten them before rolling back",
			applicationNameLengthVersion, count, legacyApplicationNameMaxLength,
		)
	}
	return nil
}
