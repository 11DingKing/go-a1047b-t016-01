# Bug Reproduction

## 包的性质

当前 test_model_fix 保存的是被测模型修复后的结果源码，不是初始含 Bug 源码。要复现原始缺陷，必须检出下面固定的 parent SHA；不要在当前修复结果源码上期待重新出现修复前失败。生成系统使用的可信验证补丁和完整验证日志仅在本地留存，不提交到结果分支。

## 问题现象

甩货换到下一航次时该失败却返回成功，帮我修掉。

现象：

1. VG-001 上一笔已锁舱、已配温控的订舱要甩到下一航次 VG-002。VG-002 上那个温控舱位 SP-004 已经被另一笔订舱占着。
2. 调 POST /api/bookings/{id}/roll 传 new_space_id=SP-004，接口返回 200 {"status":"rolled_to_next_voyage"}，没有任何错误。
3. 但查数据：被甩的这笔订舱 space_id 已经写成 SP-004、voyage_id 也改成 VG-002，而 SP-004 的 reserved_by 还是原来那笔订舱 —— 同一个舱位被两笔订舱同时认领。
4. 它原来那个已经 confirmed 的舱位还被放回了可用池，等于把锁好的舱位白送出去。
5. 传一个根本不存在的舱位号（比如 SP-DOES-NOT-EXIST）也一样返回 200，订舱的 space_id 直接被写成这个不存在的号。
6. 目标舱位确实空闲时甩货是正常的：换航次、换舱位、老舱位释放都对。

复现：先让另一笔订舱占住 VG-002 的 SP-004，再对 VG-001 上那笔订舱发起 roll 并指定 SP-004；另外再试一次传不存在的舱位号。

期望行为：
- 目标舱位被别人占着、或者舱位号不存在时，甩货必须失败并把失败原因返回给调用方，调用方要能用哨兵错误分别识别「舱位不可用」和「舱位不存在」（errors.Is 可匹配，不比错误字符串）；
- 失败时不能改这笔订舱的 space_id 和 voyage_id，不能把它原来的舱位放回可用池，别人占着的舱位归属也不能变；
- 目标舱位空闲时甩货照旧成功：订舱迁到下一航次、占上新舱位、老舱位释放。

修完请保证 go test -timeout=120s -count=1 ./... 全绿。

## 含 Bug 版本

- 仓库：11DingKing/go-a1047b-t016-01
- 仓库地址：https://github.com/11DingKing/go-a1047b-t016-01.git
- parent SHA：094744c0ed7fa610c5a9db1e249d7003e2115fbe

## 复现步骤

```bash
git clone -- https://github.com/11DingKing/go-a1047b-t016-01.git bug-repro
cd bug-repro
git checkout --detach 094744c0ed7fa610c5a9db1e249d7003e2115fbe
go test -timeout=120s -count=1 -run "^TestRollCargo" ./internal/app/ -v
```

## 双架构完整错误信息

### linux/amd64

- 容器内复现预期退出码：1
- 容器内复现实际退出码：1

stdout：

```text
$ go test -timeout=120s -count=1 -run "^TestRollCargo" ./internal/app/ -v
=== RUN   TestRollCargoRejectsSpaceHeldByAnotherBooking
    roll_target_space_test.go:54: rolling onto a space that another booking already holds must fail
--- FAIL: TestRollCargoRejectsSpaceHeldByAnotherBooking (0.00s)
=== RUN   TestRollCargoRejectsUnknownTargetSpace
    roll_target_space_test.go:93: rolling onto a space that does not exist must fail
--- FAIL: TestRollCargoRejectsUnknownTargetSpace (0.00s)
=== RUN   TestRollCargoStillMovesCargoToAFreeSpace
--- PASS: TestRollCargoStillMovesCargoToAFreeSpace (0.00s)
FAIL
FAIL	arcticexpress/internal/app	0.043s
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
$ go test -timeout=120s -count=1 -run "^TestRollCargo" ./internal/app/ -v
=== RUN   TestRollCargoRejectsSpaceHeldByAnotherBooking
    roll_target_space_test.go:54: rolling onto a space that another booking already holds must fail
--- FAIL: TestRollCargoRejectsSpaceHeldByAnotherBooking (0.00s)
=== RUN   TestRollCargoRejectsUnknownTargetSpace
    roll_target_space_test.go:93: rolling onto a space that does not exist must fail
--- FAIL: TestRollCargoRejectsUnknownTargetSpace (0.00s)
=== RUN   TestRollCargoStillMovesCargoToAFreeSpace
--- PASS: TestRollCargoStillMovesCargoToAFreeSpace (0.00s)
FAIL
FAIL	arcticexpress/internal/app	0.001s
FAIL

```

stderr：

```text
(empty)
```

## 通过条件

通过标准（bugfix）：
1. 定向复现命令在修复后全部通过：
   go test -timeout=120s -count=1 -run "^TestRollCargo" ./internal/app/ -v
2. 全量回归通过：go test -timeout=120s -count=1 ./...（本仓库全量可跑，未做范围收敛）
3. go build ./... 与 go vet ./... 均为 exit 0
4. linux/amd64 与 linux/arm64 两个架构下上述命令均通过
5. 断言的是公开行为：甩货接口的返回错误链（errors.Is 匹配 store.ErrSpaceUnavailable / store.ErrNotFound，不断言错误文本）以及失败后的订舱归属与舱位状态；覆盖「目标舱位被占」「目标舱位不存在」「目标舱位空闲仍成功」三种情形
6. 不得通过修改或跳过测试、放宽断言使结果变绿
