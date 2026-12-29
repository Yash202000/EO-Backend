package database_test

import (
	"testing"

	"github.com/automax/backend/internal/config"
	"github.com/automax/backend/internal/database"
	"github.com/automax/backend/internal/models"
	"github.com/automax/backend/internal/testdb"
)

// The server migrates and seeds on every start, so both must work on an empty
// database and change nothing when they run again.
func TestMigrateAndSeed(t *testing.T) {
	for _, clientCode := range []string{"", "EPM940"} {
		t.Run("client="+clientCode, func(t *testing.T) {
			t.Parallel()
			db := testdb.New(t)
			cfg := config.Load()
			cfg.ClientCode = clientCode
			cfg.GoalManagement.Enabled = true

			var first map[string]int64
			for run := 1; run <= 2; run++ {
				if err := database.Migrate(db, cfg); err != nil {
					t.Fatalf("migrate, run %d: %v", run, err)
				}
				if err := database.Seed(db, cfg); err != nil {
					t.Fatalf("seed, run %d: %v", run, err)
				}

				counts := map[string]int64{}
				for name, model := range map[string]any{
					"permissions": &models.Permission{},
					"roles":       &models.Role{},
					"users":       &models.User{},
					"workflows":   &models.Workflow{},
				} {
					var n int64
					if err := db.Model(model).Count(&n).Error; err != nil {
						t.Fatal(err)
					}
					if n == 0 {
						t.Errorf("run %d: no %s were seeded", run, name)
					}
					counts[name] = n
				}
				if run == 1 {
					first = counts
					continue
				}
				for name, n := range counts {
					if n != first[name] {
						t.Errorf("%s: %d after the first run, %d after the second", name, first[name], n)
					}
				}
			}
		})
	}
}
