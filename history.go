package main

import (
	"database/sql"
	"encoding/json"
	"log"
	"net/http"
	"time"

	_ "modernc.org/sqlite"
)

type record struct {
	http.ResponseWriter `json:"-"`
	At                  int64
	Model               string
	Status              int
	Duration            int64
	Tokens              int
	Error               string
}

func (entry *record) WriteHeader(status int) {
	entry.Status = status
	entry.ResponseWriter.WriteHeader(status)
}

func openHistory(path string) (*sql.DB, error) {
	db, err := sql.Open("sqlite", path)
	if err != nil {
		return nil, err
	}
	db.SetMaxOpenConns(1)
	_, err = db.Exec(`PRAGMA journal_mode=WAL;
 CREATE TABLE IF NOT EXISTS requests (stamp INTEGER,model TEXT,status INTEGER,ms INTEGER,tokens INTEGER,problem TEXT);
 CREATE INDEX IF NOT EXISTS request_time ON requests(stamp);`)
	return db, err
}

func (app *bridge) serveChat(writer http.ResponseWriter, request *http.Request) {
	start := time.Now()
	entry := &record{ResponseWriter: writer, Status: 200}
	app.chat(entry, request)
	_, err := app.db.Exec("INSERT INTO requests VALUES(?,?,?,?,?,?)", start.Unix(), entry.Model, entry.Status, time.Since(start).Milliseconds(), entry.Tokens, entry.Error)
	if err != nil {
		log.Print("cannot persist request metrics")
	}
}

func (app *bridge) history(writer http.ResponseWriter) {
	now := time.Now()
	today := time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, now.Location())
	rows, err := app.db.Query("SELECT stamp,model,status,ms,tokens,problem FROM requests ORDER BY rowid DESC LIMIT 200")
	if err != nil {
		fail(writer, 500, "无法读取请求记录")
		return
	}
	defer rows.Close()
	logs := []record{}
	for rows.Next() {
		var entry record
		if rows.Scan(&entry.At, &entry.Model, &entry.Status, &entry.Duration, &entry.Tokens, &entry.Error) != nil {
			fail(writer, 500, "读取记录失败")
			return
		}
		logs = append(logs, entry)
	}
	if rows.Err() != nil {
		fail(writer, 500, "读取记录失败")
		return
	}
	days := make([]struct {
		Date                   string
		Count, Success, Tokens int
	}, 7)
	for index := range days {
		day := today.AddDate(0, 0, index-6)
		item := &days[index]
		item.Date = day.Format("01/02")
		err = app.db.QueryRow("SELECT count(*),count(*) FILTER (WHERE status=200),coalesce(sum(tokens),0) FROM requests WHERE stamp>=? AND stamp<?", day.Unix(), day.AddDate(0, 0, 1).Unix()).Scan(&item.Count, &item.Success, &item.Tokens)
		if err != nil {
			fail(writer, 500, "无法读取统计")
			return
		}
	}
	json.NewEncoder(writer).Encode(map[string]any{"logs": logs, "days": days})
}
