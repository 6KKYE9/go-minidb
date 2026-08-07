package main

import (
	"encoding/json"
	"flag"
	"fmt"
	"os"
	"strings"

	"go-minidb/internal/db"
)

var dbPath = "minidb.json"

func run() error {
	insert := flag.String("insert", "", "插入: 表名 key=val,key=val...")
	selectT := flag.String("select", "", "查询表名")
	where := flag.String("where", "", "WHERE key=val")
	order := flag.String("order", "", "ORDER BY key")
	deleteT := flag.String("delete", "", "删除表名")
	tables := flag.Bool("tables", false, "列出所有表")
	flag.Parse()

	s, err := db.Load(dbPath)
	if err != nil {
		return err
	}

	switch {
	case *insert != "":
		parts := strings.SplitN(*insert, " ", 2)
		if len(parts) < 2 {
			return fmt.Errorf("格式: -insert 表名 key=val,...")
		}
		table := parts[0]
		row := db.KV{}
		for _, kv := range strings.Split(parts[1], ",") {
			p := strings.SplitN(strings.TrimSpace(kv), "=", 2)
			if len(p) == 2 {
				row[p[0]] = p[1]
			}
		}
		s.Insert(table, row)
		s.Save()
		fmt.Printf("插入到 %s: %v\n", table, row)
	case *selectT != "":
		rows := s.Select(*selectT, *where, *order)
		if len(rows) == 0 {
			fmt.Println("(空)")
			return nil
		}
		fmt.Printf("[%s] %d 行:\n", *selectT, len(rows))
		for _, row := range rows {
			data, _ := json.Marshal(row)
			fmt.Println(string(data))
		}
	case *deleteT != "":
		if *where == "" {
			return fmt.Errorf("-delete 需要 -where")
		}
		n := s.Delete(*deleteT, *where)
		s.Save()
		fmt.Printf("从 %s 删除了 %d 行\n", *deleteT, n)
	case *tables:
		for _, name := range s.ListTables() {
			fmt.Println(name)
		}
	default:
		return fmt.Errorf("用法: -insert/-select/-delete/-tables")
	}
	return nil
}

func main() {
	if err := run(); err != nil {
		fmt.Fprintln(os.Stderr, "错误:", err)
		os.Exit(1)
	}
}
