# 参与开发

English below.

1. 小的修正可以直接提 Pull Request。新功能请先提 Issue 说明用途，商量好再动手，免得白做。
2. 本仓库由完整产品的源码导出，合并的代码会先进入完整产品，再随下一版导出到这里。第一次提交时，请在 Pull Request 里回复一句话，表示同意 [CLA](CLA.md)。
3. 改了功能，请同时加上能重现问题或验证功能的测试。
4. 数据库的写法要同时适用于 SQLite 和 PostgreSQL。
5. 界面文字用中文写在代码里，英文放在 `web/src/en.json` 和 `internal/i18n/en.json`，两边都要加。

提交前请运行：

```bash
cd web && npm ci && npm run check && npm run build && cd ..
gofmt -l cmd internal web/embed.go      # 不应有输出
go vet ./...
go test ./...
```

在 PostgreSQL 上测试时，设置 `SMARTIOT_TEST_DB=postgres` 和 `SMARTIOT_TEST_PG=主机:端口`。测试用账号 `smartiot` 连接，这个账号要能建库。请用专门的测试数据库服务，不要指向正式环境。

---

1. Send small fixes as a pull request. For a new feature, open an issue first so that we can agree on it.
2. This repository is exported from the source of the complete product. Merged code goes there first and comes back with the next export. With your first pull request, reply with one sentence to accept the [CLA](CLA.md).
3. Add a test that reproduces the problem or checks the feature.
4. Database code has to work on SQLite and on PostgreSQL.
5. Texts of the user interface are written in Chinese in the code; the English texts are in `web/src/en.json` and `internal/i18n/en.json`.

Run the commands above before you send a pull request.
