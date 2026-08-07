# go-minidb

命令行小型键值数据库。JSON 持久化，支持类 SQL 操作。

## 用法

```
go-minidb -insert "users name=alice,age=30"
go-minidb -insert "users name=bob,age=25"
go-minidb -select users
go-minidb -select users -where "age=25"
go-minidb -select users -order name
go-minidb -delete users -where "name=alice"
go-minidb -tables
```

数据存 `minidb.json`。
