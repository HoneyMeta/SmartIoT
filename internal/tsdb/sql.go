package tsdb

import (
	"fmt"
	"log/slog"
	"time"

	"golang.org/x/sync/errgroup"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"

	"smartiot/internal/model"
)

// sqlStore keeps the history in the relational database.
type sqlStore struct {
	db   *gorm.DB
	name string
}

func newSQL(db *gorm.DB) (Store, error) {
	return &sqlStore{db: db, name: db.Dialector.Name()}, nil
}

func (s *sqlStore) Name() string {
	return s.name
}

func (s *sqlStore) Write(l []Point) error {
	l = dedupe(l)
	if s.name == "postgres" {
		return s.writeParts(l)
	}
	rows := make([]model.TSPoint, len(l))
	for i, p := range l {
		rows[i] = model.TSPoint{DeviceID: p.Device, Ident: p.Ident, TS: p.TS, Num: p.Num, Str: p.Str, At: time.UnixMilli(p.TS)}
	}
	const n = 2000
	on := clause.OnConflict{Columns: []clause.Column{{Name: "device_id"}, {Name: "ident"}, {Name: "ts"}}, DoUpdates: clause.AssignmentColumns([]string{"num", "str"})}
	return s.db.Transaction(func(tx *gorm.DB) error {
		return tx.Clauses(on).CreateInBatches(rows, n).Error
	})
}

// writeParts shares a large batch among several connections, because one of them keeps only one processor of the database busy. A device stays in one
// part, so the parts never wait for each other. If one fails, the batch is written again as a whole, which changes nothing in the others.
func (s *sqlStore) writeParts(l []Point) error {
	if len(l) < 4000 {
		return s.writeArrays(l)
	}
	parts := make([][]Point, 4)
	for _, p := range l {
		k := uint64(p.Device) % 4
		parts[k] = append(parts[k], p)
	}
	var g errgroup.Group
	for _, p := range parts {
		if len(p) > 0 {
			g.Go(func() error { return s.writeArrays(p) })
		}
	}
	return g.Wait()
}

// writeArrays sends whole columns instead of five parameters per row, which PostgreSQL takes in a fraction of the time.
func (s *sqlStore) writeArrays(l []Point) error {
	dev, ts, at := make([]int64, len(l)), make([]int64, len(l)), make([]time.Time, len(l))
	ident, num, str := make([]string, len(l)), make([]*float64, len(l)), make([]*string, len(l))
	for i, p := range l {
		dev[i], ts[i], at[i], ident[i], num[i], str[i] = p.Device, p.TS, time.UnixMilli(p.TS), p.Ident, p.Num, p.Str
	}
	d, err := s.db.DB()
	if err != nil {
		return err
	}
	_, err = d.Exec(`INSERT INTO iot_ts (device_id, ident, ts, num, str, at_)
		SELECT * FROM unnest($1::bigint[], $2::text[], $3::bigint[], $4::float8[], $5::text[], $6::timestamptz[])
		ON CONFLICT (device_id, ident, ts) DO UPDATE SET num = excluded.num, str = excluded.str`, dev, ident, ts, num, str, at)
	return err
}

func (s *sqlStore) q(device int64, ident string, from, to int64) *gorm.DB {
	return s.db.Model(&model.TSPoint{}).Where("device_id = ? AND ident = ? AND ts >= ? AND ts <= ?", device, ident, from, to)
}

func (s *sqlStore) Range(device int64, ident string, from, to int64, desc bool, offset, limit int) ([]Row, error) {
	ord := "ts"
	if desc {
		ord = "ts desc"
	}
	var l []model.TSPoint
	if err := s.q(device, ident, from, to).Select("ts", "num", "str").Order(ord).Offset(offset).Limit(limit).Find(&l).Error; err != nil {
		return nil, err
	}
	out := make([]Row, len(l))
	for i, x := range l {
		out[i] = Row{TS: x.TS, Num: x.Num, Str: x.Str}
	}
	return out, nil
}

func (s *sqlStore) Count(device int64, ident string, from, to int64) (n int64, err error) {
	err = s.q(device, ident, from, to).Count(&n).Error
	return
}

func (s *sqlStore) Buckets(device int64, ident string, from, to, step int64) ([]Bucket, error) {
	// Integer arithmetic gives the slice on every database; only the spelling of the division differs.
	off := offset()
	k := fmt.Sprintf("((ts + %d) / %d)", off, step)
	var l []struct {
		K        int64
		Avg      float64
		Min      float64
		Max      float64
		Sum      float64
		Cnt      int64
		TMin     int64
		TMax     int64
		Reserved int64 `gorm:"-"`
	}
	sel := k + ` AS "k", AVG(num) AS "avg", MIN(num) AS "min", MAX(num) AS "max", SUM(num) AS "sum", COUNT(*) AS "cnt", MIN(ts) AS "t_min", MAX(ts) AS "t_max"`
	if err := s.q(device, ident, from, to).Where("num IS NOT NULL").Select(sel).Group(k).Order(k).Limit(20000).Find(&l).Error; err != nil {
		return nil, err
	}
	if len(l) == 0 {
		return []Bucket{}, nil
	}
	// The first and last value of each slice, looked up by key.
	ts := make([]int64, 0, 2*len(l))
	for _, x := range l {
		ts = append(ts, x.TMin, x.TMax)
	}
	val := map[int64]float64{}
	for i := 0; i < len(ts); i += 500 {
		var v []model.TSPoint
		if err := s.db.Model(&model.TSPoint{}).Select("ts", "num").Where("device_id = ? AND ident = ? AND ts IN ?", device, ident, ts[i:min(i+500, len(ts))]).
			Find(&v).Error; err != nil {
			return nil, err
		}
		for _, x := range v {
			if x.Num != nil {
				val[x.TS] = *x.Num
			}
		}
	}
	out := make([]Bucket, len(l))
	for i, x := range l {
		out[i] = Bucket{TS: x.K*step - off, Avg: x.Avg, Min: x.Min, Max: x.Max, Sum: x.Sum, Count: x.Cnt, First: val[x.TMin], Last: val[x.TMax]}
	}
	return out, nil
}

func (s *sqlStore) Clean(before int64) (int64, error) {
	total := int64(0)
	// Small steps keep the write lock of SQLite short.
	for {
		var ids []model.TSPoint
		if err := s.db.Model(&model.TSPoint{}).Select("device_id", "ident", "ts").Where("at_ < ?", time.UnixMilli(before)).Order("at_").Limit(1).Find(&ids).Error; err != nil {
			return total, err
		}
		if len(ids) == 0 {
			return total, nil
		}
		// One hour of data at a time, starting with the oldest.
		end := min(ids[0].TS+3600_000, before)
		r := s.db.Where("at_ < ?", time.UnixMilli(end)).Delete(&model.TSPoint{})
		if r.Error != nil {
			return total, r.Error
		}
		if r.RowsAffected == 0 {
			slog.Warn("history clean-up made no progress", "before", end)
			return total, nil
		}
		total += r.RowsAffected
	}
}

func (s *sqlStore) DropDevice(device int64) error {
	return s.db.Where("device_id = ?", device).Delete(&model.TSPoint{}).Error
}

func (s *sqlStore) Close() error { return nil }
