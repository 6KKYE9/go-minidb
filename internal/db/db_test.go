package db

import (
	"testing"
)

func TestInsertSelect(t *testing.T) {
	s := testStore(t)
	s.Insert("users", KV{"name": "alice", "age": "30"})
	s.Insert("users", KV{"name": "bob", "age": "25"})

	rows := s.Select("users", "", "")
	if len(rows) != 2 {
		t.Fatalf("应有 2 行，实际 %d", len(rows))
	}
}

func TestWhere(t *testing.T) {
	s := testStore(t)
	s.Insert("users", KV{"name": "alice", "age": "30"})
	s.Insert("users", KV{"name": "bob", "age": "25"})

	rows := s.Select("users", "name=bob", "")
	if len(rows) != 1 || rows[0]["age"] != "25" {
		t.Fatal("where 筛选不对")
	}
}

func TestOrderBy(t *testing.T) {
	s := testStore(t)
	s.Insert("users", KV{"name": "bob", "age": "25"})
	s.Insert("users", KV{"name": "alice", "age": "30"})

	rows := s.Select("users", "", "name")
	if rows[0]["name"] != "alice" {
		t.Fatal("排序应为 alice 在前")
	}
}

func TestDelete(t *testing.T) {
	s := testStore(t)
	s.Insert("users", KV{"name": "alice"})
	s.Insert("users", KV{"name": "bob"})

	n := s.Delete("users", "name=alice")
	if n != 1 {
		t.Fatal("应删除 1 行")
	}
	if len(s.Select("users", "", "")) != 1 {
		t.Fatal("删除后应有 1 行")
	}
}

func TestSaveReload(t *testing.T) {
	p := t.TempDir() + "/db.json"
	s, _ := Load(p)
	s.Insert("t", KV{"k": "v"})
	s.Save()

	s2, _ := Load(p)
	rows := s2.Select("t", "", "")
	if len(rows) != 1 || rows[0]["k"] != "v" {
		t.Fatal("重新加载后数据不一致")
	}
}

func testStore(t *testing.T) *Store {
	t.Helper()
	s, _ := Load(t.TempDir() + "/db.json")
	return s
}
