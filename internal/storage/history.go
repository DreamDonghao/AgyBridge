package storage

import (
	"database/sql"
	"time"

	_ "modernc.org/sqlite"
)

type History struct{ db *sql.DB }

func (store *History) Close() error { return store.db.Close() }

type Entry struct {
	At       int64
	Model    string
	Status   int
	Duration int64
	Tokens   int
	Error    string
}

func Open(path string) (*History, error) {
	db, err := sql.Open("sqlite", path)
	if err != nil {
		return nil, err
	}
	db.SetMaxOpenConns(1)
	_, err = db.Exec(`PRAGMA journal_mode=WAL;
 CREATE TABLE IF NOT EXISTS requests (stamp INTEGER,model TEXT,status INTEGER,ms INTEGER,tokens INTEGER,problem TEXT);
 CREATE INDEX IF NOT EXISTS request_time ON requests(stamp);`)
	if err != nil {
		db.Close()
		return nil, err
	}
	return &History{db: db}, nil
}

func (store *History) Add(entry Entry) error {
	_, err := store.db.Exec("INSERT INTO requests VALUES(?,?,?,?,?,?)", entry.At, entry.Model, entry.Status, entry.Duration, entry.Tokens, entry.Error)
	return err
}

func (store *History) Summary() (map[string]any, error) {
	now := time.Now()
	today := time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, now.Location())
	rows, err := store.db.Query("SELECT stamp,model,status,ms,tokens,problem FROM requests ORDER BY rowid DESC LIMIT 200")
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	logs := []Entry{}
	for rows.Next() {
		var entry Entry
		if err := rows.Scan(&entry.At, &entry.Model, &entry.Status, &entry.Duration, &entry.Tokens, &entry.Error); err != nil {
			return nil, err
		}
		logs = append(logs, entry)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	days := make([]struct {
		Date                   string
		Count, Success, Tokens int
	}, 7)
	for index := range days {
		day := today.AddDate(0, 0, index-6)
		item := &days[index]
		item.Date = day.Format("01/02")
		err = store.db.QueryRow("SELECT count(*),count(*) FILTER (WHERE status=200),coalesce(sum(tokens),0) FROM requests WHERE stamp>=? AND stamp<?", day.Unix(), day.AddDate(0, 0, 1).Unix()).Scan(&item.Count, &item.Success, &item.Tokens)
		if err != nil {
			return nil, err
		}
	}
	return map[string]any{"logs": logs, "days": days}, nil
}
