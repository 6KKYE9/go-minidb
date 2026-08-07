package db

import (
	"encoding/json"
	"os"
	"sort"
	"strings"
)

// KV 是一行数据。
type KV map[string]string

// Table 是一个表。
type Table struct {
	Rows []KV `json:"rows"`
}

// Store 是内存数据库。
type Store struct {
	path   string
	tables map[string]*Table
}

func Load(path string) (*Store, error) {
	s := &Store{path: path, tables: map[string]*Table{}}
	data, err := os.ReadFile(path)
	if err != nil {
		if os.IsNotExist(err) {
			return s, nil
		}
		return nil, err
	}
	if len(data) == 0 {
		return s, nil
	}
	return s, json.Unmarshal(data, &s.tables)
}

func (s *Store) Save() error {
	data, err := json.MarshalIndent(s.tables, "", "  ")
	if err != nil {
		return err
	}
	return os.WriteFile(s.path, data, 0o644)
}

func (s *Store) Insert(table string, row KV) {
	t := s.table(table)
	t.Rows = append(t.Rows, row)
}

func (s *Store) table(name string) *Table {
	t, ok := s.tables[name]
	if !ok {
		t = &Table{}
		s.tables[name] = t
	}
	return t
}

// Select 查询。where 格式为 "key=value"，留空返回全部。
func (s *Store) Select(table, where string, orderBy string) []KV {
	t, ok := s.tables[table]
	if !ok {
		return nil
	}
	var out []KV
	for _, row := range t.Rows {
		if where == "" {
			out = append(out, copyRow(row))
			continue
		}
		parts := strings.SplitN(where, "=", 2)
		if len(parts) == 2 && row[parts[0]] == parts[1] {
			out = append(out, copyRow(row))
		}
	}
	if orderBy != "" {
		sort.Slice(out, func(i, j int) bool {
			return out[i][orderBy] < out[j][orderBy]
		})
	}
	return out
}

func (s *Store) Delete(table, where string) int {
	t, ok := s.tables[table]
	if !ok {
		return 0
	}
	parts := strings.SplitN(where, "=", 2)
	if len(parts) != 2 {
		return 0
	}
	n := 0
	filtered := t.Rows[:0]
	for _, row := range t.Rows {
		if row[parts[0]] == parts[1] {
			n++
		} else {
			filtered = append(filtered, row)
		}
	}
	t.Rows = filtered
	return n
}

func (s *Store) ListTables() []string {
	var names []string
	for n := range s.tables {
		names = append(names, n)
	}
	sort.Strings(names)
	return names
}

func copyRow(src KV) KV {
	dst := make(KV, len(src))
	for k, v := range src {
		dst[k] = v
	}
	return dst
}

var _ = sort.Strings
