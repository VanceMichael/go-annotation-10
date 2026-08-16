# Bug Reproduction

## 包的性质

当前 test_model_fix 保存的是被测模型修复后的结果源码，不是初始含 Bug 源码。要复现原始缺陷，必须检出下面固定的 parent SHA；不要在当前修复结果源码上期待重新出现修复前失败。生成系统使用的可信验证补丁和完整验证日志仅在本地留存，不提交到结果分支。

## 问题现象

灾情归档的事务回滚好像没生效，脏数据进库了。

```
$ ./quakectl report submit --batch-size 2 --inject-invalid
{
  "submitted": 6,
  "archived_before": 7,
  "archived_after": 12,
  "commits": 2,
  "rollbacks": 0,
  "ok": false,
  "message": "archive: 第 6 条灾情记录未通过校验: model: 灾情记录非法: 分区 id-aru 灾情计数不得为负"
}
$ echo $?
2
```

命令确实报了错、退出码也非 0，错误信息把那条非法记录指得很准。但归档条数从 7 涨到了 12，rollbacks 计数还是 0，commits 反而加了 1 —— 也就是说这批带着非法记录的数据被整体提交进去了。

按约定，批次里只要有一条记录校验不过就必须整批回滚，归档条数应该和调用前一样是 7。全是合法记录的批次提交行为是正常的。

请先不要改代码。先帮我定位根因，讲清楚为什么错误已经正确返回了、回滚分支却没有走到，并给出实际执行过的复现命令和观察到的输出作为证据。确认结论之后再讨论修法。

## 含 Bug 版本

- 仓库：VanceMichael/go-annotation-10
- 仓库地址：https://github.com/VanceMichael/go-annotation-10.git
- parent SHA：11118926df8d03017f44c6e8712a651197a2a928

## 复现步骤

```bash
git clone -- https://github.com/VanceMichael/go-annotation-10.git bug-repro
cd bug-repro
git checkout --detach 11118926df8d03017f44c6e8712a651197a2a928
go test ./internal/archive/ -run "TestCommitRollsBackWholeBatchOnInvalidRecord|TestCommitRollsBackOnFirstRecordInvalid|TestCommitRollsBackOnEventMismatch|TestCasualtiesUnaffectedByFailedCommit|TestStatsAfterMixedCommits" -count=1
```

## 双架构完整错误信息

### linux/amd64

- 容器内复现预期退出码：1
- 容器内复现实际退出码：1

stdout：

```text
$ go test ./internal/archive/ -run "TestCommitRollsBackWholeBatchOnInvalidRecord|TestCommitRollsBackOnFirstRecordInvalid|TestCommitRollsBackOnEventMismatch|TestCasualtiesUnaffectedByFailedCommit|TestStatsAfterMixedCommits" -count=1
--- FAIL: TestCommitRollsBackWholeBatchOnInvalidRecord (0.00s)
    archive_test.go:69: 失败批次不应写入归档: 调用前 1 条, 调用后 2 条
--- FAIL: TestCommitRollsBackOnEventMismatch (0.00s)
    archive_test.go:104: 归档条数 = 1, 期望 0
--- FAIL: TestCasualtiesUnaffectedByFailedCommit (0.00s)
    archive_test.go:126: 失败批次污染了合计值: 期望 47, 实际 147
--- FAIL: TestStatsAfterMixedCommits (0.00s)
    archive_test.go:151: Commits = 3, 期望 2
    archive_test.go:154: Rollbacks = 0, 期望 1
FAIL
FAIL	quakeops/internal/archive	0.031s
FAIL

```

stderr：

```text
(empty)
```

### linux/arm64

- 容器内复现预期退出码：1
- 容器内复现实际退出码：1

stdout：

```text
$ go test ./internal/archive/ -run "TestCommitRollsBackWholeBatchOnInvalidRecord|TestCommitRollsBackOnFirstRecordInvalid|TestCommitRollsBackOnEventMismatch|TestCasualtiesUnaffectedByFailedCommit|TestStatsAfterMixedCommits" -count=1
--- FAIL: TestCommitRollsBackWholeBatchOnInvalidRecord (0.00s)
    archive_test.go:69: 失败批次不应写入归档: 调用前 1 条, 调用后 2 条
--- FAIL: TestCommitRollsBackOnEventMismatch (0.00s)
    archive_test.go:104: 归档条数 = 1, 期望 0
--- FAIL: TestCasualtiesUnaffectedByFailedCommit (0.00s)
    archive_test.go:126: 失败批次污染了合计值: 期望 47, 实际 147
--- FAIL: TestStatsAfterMixedCommits (0.00s)
    archive_test.go:151: Commits = 3, 期望 2
    archive_test.go:154: Rollbacks = 0, 期望 1
FAIL
FAIL	quakeops/internal/archive	0.002s
FAIL

```

stderr：

```text
(empty)
```

## 通过条件

目标仓库零改动（git status 干净，无新增、修改或删除文件）。
准确指出出问题的 Go 文件与具体符号。
说明该符号的错误行为如何导致收尾逻辑无法看到函数最终返回的错误，从而在校验失败时仍走提交分支，造成脏数据入库、rollbacks 计数不增长。
给出实际执行过的复现命令与观察到的输出作为证据，而非仅凭阅读代码推断。
