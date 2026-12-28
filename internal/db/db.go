// Package db opens the relational database and keeps its schema up to date.
package db

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"strings"
	"time"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"
	"gorm.io/gorm/logger"
	"gorm.io/gorm/schema"

	"smartiot/internal/conf"
	"smartiot/internal/model"
)

// Open connects, creates or extends the tables and runs the pending data migrations.
func Open(c *conf.Config) (*gorm.DB, error) {
	d, err := Dialector(c.DB.Driver, c.DB.DSN)
	if err != nil {
		return nil, err
	}
	lv := logger.Error
	if c.Debug {
		lv = logger.Warn
	}
	g, err := gorm.Open(d, &gorm.Config{
		Logger: logger.New(slogWriter{}, logger.Config{SlowThreshold: time.Second, LogLevel: lv, IgnoreRecordNotFoundError: true, ParameterizedQueries: true}),
		// Relations are plain id columns; the application checks them.
		DisableForeignKeyConstraintWhenMigrating: true,
		SkipDefaultTransaction:                   true,
		TranslateError:                           true,
		NamingStrategy:                           Namer{},
	})
	if err != nil {
		return nil, fmt.Errorf("open %s: %w", c.DB.Driver, err)
	}
	sq, err := g.DB()
	if err != nil {
		return nil, err
	}
	if c.DB.Driver == "sqlite" {
		// SQLite has one writer. WAL plus a busy timeout lets readers go on while it writes.
		sq.SetMaxOpenConns(8)
	} else {
		sq.SetMaxOpenConns(max(c.DB.MaxOpen, 5))
		sq.SetConnMaxLifetime(30 * time.Minute)
	}
	if err := migrate(g); err != nil {
		return nil, err
	}
	if c.DB.Driver != "sqlite" {
		// PostgreSQL refuses a statement that was prepared before its table got new columns, so nothing prepared so far is used again.
		sq.SetMaxIdleConns(0)
		sq.SetMaxIdleConns(10)
	}
	return g, nil
}

// Namer appends an underscore to column names that are reserved words in some database (key → key_), so that hand-written conditions work without
// quoting.
type Namer struct {
	schema.NamingStrategy
}

var reserved = func() map[string]bool {
	m := map[string]bool{}
	for _, w := range strings.Fields(`access add all alter and any array as asc at audit authorization backup begin between bigint binary bit blob both break browse
		bulk by cascade case cast change char character check checkpoint close cluster collate column comment commit compress compute condition connect constraint
		contains context continue convert count create cross cube current current_date current_time current_timestamp current_user cursor database date day deallocate
		dec decimal declare default deferrable delay delete deny desc describe disk distinct distributed div do domain double drop dual dump each else end errlvl
		escape except exclusive exec execute exists exit explain external false fetch file fill fillfactor float for force foreign freetext from full fulltext
		function generated get grant group grouping groups having high_priority holdlock hour identified identity if ignore immediate in increment index infile
		initial initially inner inout insert int integer intersect interval into is iterate join key keys kill lateral leading leave left level like limit linear
		lines load local localtime localtimestamp lock long longblob loop low_priority match maxextents maxvalue merge minus minute mode modify month natural new no
		noaudit nocheck nocompress nonclustered not nowait null nullif number numeric object of off offline offset old on online only open option optionally or
		order out outer outfile over partition pctfree percent pivot plan position precision primary print prior privileges proc procedure public purge raiserror
		range rank raw read reads real reconfigure record recursive ref references regexp release rename repeat replace replication require resignal resource restore
		restrict return revert revoke right rlike role rollback row rowcount rowid rownum rows rule save schema schemas second section select separator session
		session_user set setuser share show shutdown signal size smallint some spatial sql ssl start starting statistics successful synonym sysdate system
		system_user table tablesample terminated text textsize then time timestamp tinyint to top trailing tran transaction trigger true truncate type uid undo union
		unique unlock unpivot unsigned update updatetext usage use user using validate value values varbinary varchar varchar2 varying view virtual waitfor when
		whenever where while window with within write writetext xor year zerofill`) {
		m[w] = true
	}
	// Harmless in every supported database and used all over the queries.
	for _, w := range strings.Fields("type role value position no text") {
		delete(m, w)
	}
	return m
}()

func (n Namer) ColumnName(table, column string) string {
	c := n.NamingStrategy.ColumnName(table, column)
	if strings.EqualFold(column, "iccid") { // not icc_id
		c = "iccid"
	}
	if reserved[c] {
		c += "_"
	}
	return c
}

type slogWriter struct{}

func (slogWriter) Printf(f string, a ...any) {
	for _, x := range a {
		if err, ok := x.(error); ok && errors.Is(err, context.Canceled) {
			return // the platform is stopping, or the browser did not wait
		}
	}
	slog.Warn("db: " + strings.TrimSpace(fmt.Sprintf(f, a...)))
}

func migrate(g *gorm.DB) error {
	l, err := Missing(g, model.All()...)
	if err != nil {
		return fmt.Errorf("compare tables: %w", err)
	}
	for _, m := range l {
		if err := m.add(g); err != nil {
			return fmt.Errorf("add %s: %w", m, err)
		}
	}
	for _, m := range migrations {
		var n int64
		if err := g.Model(&model.Schema{}).Where("version = ?", m.version).Count(&n).Error; err != nil {
			return err
		}
		if n > 0 {
			continue
		}
		err := g.Transaction(func(tx *gorm.DB) error {
			if err := m.run(tx); err != nil {
				return err
			}
			return tx.Create(&model.Schema{Version: m.version, Name: m.name, CreatedAt: time.Now()}).Error
		})
		if err != nil {
			return fmt.Errorf("migration %d %s: %w", m.version, m.name, err)
		}
		slog.Info("database migrated", "version", m.version, "name", m.name)
	}
	return nil
}

// Part is a table, a column or an index that the database lacks.
type Part struct {
	Table, Column, Index string
	model                any
}

func (p Part) String() string {
	switch {
	case p.Column != "":
		return "column " + p.Table + "." + p.Column
	case p.Index != "":
		return "index " + p.Index + " of " + p.Table
	}
	return "table " + p.Table
}

func (p Part) add(g *gorm.DB) error {
	m := g.Migrator()
	switch {
	case p.Column != "":
		slog.Info("database extended", "table", p.Table, "column", p.Column)
		return m.AddColumn(p.model, p.Column)
	case p.Index != "":
		slog.Info("database extended", "table", p.Table, "index", p.Index)
		return m.CreateIndex(p.model, p.Index)
	}
	return m.CreateTable(p.model)
}

// Missing compares the models with the database. GORM's AutoMigrate is not used: it also changes the type of existing columns when the database describes
// a type in other words than the model, and it would do so at every start, with all of the history in the table. What is there stays as it is; a column
// that has to change is a task for a migration.
func Missing(g *gorm.DB, models ...any) ([]Part, error) {
	var out []Part
	m := g.Migrator()
	for _, v := range models {
		st := &gorm.Statement{DB: g}
		if err := st.Parse(v); err != nil {
			return nil, err
		}
		if !m.HasTable(v) {
			out = append(out, Part{Table: st.Table, model: v})
			continue
		}
		have, err := columns(g, st.Table)
		if err != nil {
			return nil, err
		}
		for _, c := range st.Schema.DBNames {
			if !have[strings.ToLower(c)] {
				out = append(out, Part{Table: st.Table, Column: c, model: v})
			}
		}
		for _, x := range st.Schema.ParseIndexes() {
			ok := m.HasIndex(v, x.Name)
			if !ok {
				out = append(out, Part{Table: st.Table, Index: x.Name, model: v})
			}
		}
	}
	return out, nil
}

func columns(g *gorm.DB, table string) (map[string]bool, error) {
	rows, err := g.Table(table).Where("1 = 0").Rows()
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	l, err := rows.Columns()
	if err != nil {
		return nil, err
	}
	have := map[string]bool{}
	for _, c := range l {
		have[strings.ToLower(c)] = true
	}
	return have, rows.Err()
}

type migration struct {
	version int
	name    string
	run     func(tx *gorm.DB) error
}

// Data migrations, in order. New tables, columns and indexes come by themselves (Missing); put renames, other types and data fixes here and never edit
// an old entry.
var migrations = []migration{}

// Lock takes a row lock where the database supports it (SQLite serialises writers anyway). Do not combine it with Limit.
func Lock(tx *gorm.DB) *gorm.DB {
	if tx.Dialector.Name() == "sqlite" {
		return tx
	}
	return tx.Clauses(clause.Locking{Strength: "UPDATE"})
}

// IsDuplicate reports a unique-key violation.
func IsDuplicate(err error) bool { return errors.Is(err, gorm.ErrDuplicatedKey) }

// Like escapes the wildcards of a search word and wraps it in %.
func Like(s string) string { return "%" + Escape(s) + "%" }

// Escape is for LIKE ? ESCAPE '!'.
func Escape(s string) string { return strings.NewReplacer(`!`, `!!`, `%`, `!%`, `_`, `!_`).Replace(s) }
