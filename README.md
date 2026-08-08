# go-minidb

存点键值对还要布数据库？本地文件它不香吗。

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
