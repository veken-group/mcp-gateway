package observation

import (
	"testing"

	"github.com/glebarez/sqlite"
	"gorm.io/driver/postgres"
	"gorm.io/gorm"
)

func TestDatabaseSystem(t *testing.T) {
	for want, driver := range map[string]gorm.Dialector{"postgresql": postgres.Open(""), "sqlite": sqlite.Open(":memory:")} {
		db := &gorm.DB{Config: &gorm.Config{Dialector: driver}}
		if got := databaseSystem(db); got != want {
			t.Errorf("got %q want %q", got, want)
		}
	}
}
