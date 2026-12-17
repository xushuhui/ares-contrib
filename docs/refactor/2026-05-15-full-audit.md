# ares-contrib 全项目代码审计（2026-05-15）

## 审计范围

```
middleware/cors/
middleware/jwt/
middleware/requestid/
middleware/bodylimit/
middleware/ratelimiter/
middleware/gzip/
middleware/secure/
examples/basic/
```

总计 ~3878 行 Go 代码。

---

## 问题分级

### P0：影响稳定性或资源泄漏

#### P0-1 ratelimiter goroutine 无法停止（资源泄漏）

- **文件**: `middleware/ratelimiter/ratelimiter.go:201-205`
- **问题**: `New()` 内部调用 `limiter.cleanup(...)` 启动后台 goroutine，但返回给调用方的只有 `func(http.Handler) http.Handler`。`rateLimiter` 类型未导出，`Stop()` 方法对用户不可见。进程生命周期内每次调用 `New()` 都会泄漏一个 goroutine，且无法被 GC 回收。
- **影响**: 长期运行的服务中多次注册 ratelimiter（测试、热重载）时 goroutine 堆积；程序无法优雅关闭 cleanup goroutine。
- **建议**: 导出 `Middleware` 类型并暴露 `Stop()` 方法，或让 `New()` 接受 `context.Context` 参数传入 cleanup goroutine：
  ```go
  func New(ctx context.Context, opts ...Option) func(http.Handler) http.Handler
  ```

---

### P1：影响可维护性或健壮性

#### P1-1 配置错误用 panic 而非 error

- **文件**: `middleware/jwt/jwt.go:87`、`middleware/bodylimit/bodylimit.go:34`
- **问题**: `New()` 在运行时被调用，但配置错误导致 `panic`。这会在测试或动态配置场景下使整个进程崩溃，而非返回可处理的错误。
- **影响**: 调用方无法用 `recover` 之外的方式处理；测试框架看到 panic 而非测试失败。
- **建议**: 将签名函数改为返回 `(func(http.Handler) http.Handler, error)` 或在初始化时返回一个总是响应 500 的 handler（fail-open 模式）。最小改动：
  ```go
  // jwt.go:87 改为
  if o.signingKey == nil {
      return func(next http.Handler) http.Handler {
          return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
              jsonResponse(w, http.StatusInternalServerError, "middleware misconfigured")
          })
      }
  }
  ```

#### P1-2 keyFunc 每次请求都分配新闭包

- **文件**: `middleware/jwt/jwt.go:107-109`
- **问题**: `keyFunc` 在 `http.HandlerFunc` 内部定义，每次 HTTP 请求都分配一个新闭包对象。
- **影响**: 高并发下产生 GC 压力（每秒 N 请求 = N 次堆分配）。
- **建议**: 将 `keyFunc` 提升到 `New()` 返回的外层闭包中（只分配一次）：
  ```go
  // 在 return func(next http.Handler) http.Handler { 之前
  keyFunc := func(token *jwt.Token) (interface{}, error) {
      return o.signingKey, nil
  }
  ```

#### P1-3 ratelimiter 错误响应格式与其他中间件不一致

- **文件**: `middleware/ratelimiter/ratelimiter.go:222-224`
- **问题**: 直接写裸字符串 `{"error":"rate limit exceeded"}`，而 jwt 中间件使用 `jsonResponse()` + `ae.Error` 结构体。
- **影响**: API 消费者收到两种不同的错误格式，增加客户端处理复杂度。
- **建议**: 将 `jsonResponse` 提取到 `middleware/internal/` 共享包，或在各包内保持相同的错误结构：
  ```go
  w.Header().Set("Content-Type", "application/json")
  w.WriteHeader(http.StatusTooManyRequests)
  json.NewEncoder(w).Write(ae.Error{Code: 429, Message: "rate limit exceeded"})
  ```

#### P1-4 gzip 池化 writer 在未压缩路径下 Reset 目标未清理

- **文件**: `middleware/gzip/gzip.go:79-88`、`middleware/gzip/gzip.go:200-204`
- **问题**: `newGzipResponseWriter` 调用 `gw.Reset(w)` 将池中 writer 绑定到当前 `http.ResponseWriter`。当 `shouldCompress=false` 时，`Close()` 在未调用 `gw.Close()` 的情况下直接 `Put` 回池（第200-204行跳过 Close）。池中 writer 仍然持有上一个请求的 `w` 引用，造成跨请求对象引用。
- **影响**: 下一次从池取出 writer 会在 `Reset` 前短暂持有旧 writer 引用。通常无害，但在竞争检测器下可能触发警告。
- **建议**: 在 Put 前将 writer reset 到 `io.Discard`：
  ```go
  // Close() 末尾，Put 之前
  w.writer.Reset(io.Discard)
  gzipWriterPool.Put(w.writer)
  ```

---

### P2：影响可读性或性能

#### P2-1 `*bool` 三态设计难以理解

- **文件**: `middleware/gzip/gzip.go:67`
- **问题**: `shouldCompress *bool` 用 nil 表示"未决定"。这是 Go 中不常见的模式，需要在多处 nil 检查。
- **建议**: 改用显式枚举或两个字段：
  ```go
  compressionDecided bool
  shouldCompress     bool
  ```

#### P2-2 `GenerateTokenWithDefaultClaims` 签名用 `map[string]interface{}`

- **文件**: `middleware/jwt/jwt.go:194`
- **问题**: 参数类型 `map[string]interface{}` 是弱类型，函数内立即转为 `jwt.MapClaims`。公共 API 直接暴露 `jwt.MapClaims` 更清晰且省去一次 map 拷贝。
- **建议**:
  ```go
  func GenerateTokenWithDefaultClaims(signingKey []byte, claims jwt.MapClaims, opts ...Option) (string, error) {
      return GenerateToken(signingKey, claims, opts...)
  }
  ```

#### P2-3 ratelimiter IP 提取在反向代理场景下静默失效

- **文件**: `middleware/ratelimiter/ratelimiter.go:159-187`
- **问题**: `extractIP` 优先 RemoteAddr，仅 RemoteAddr 解析失败时才用 `X-Forwarded-For`。在 Nginx/Traefik 反代部署中 RemoteAddr 是代理 IP，所有请求共用同一 IP，rate limit 对所有用户合并计算。
- **影响**: 反代场景下 rate limiter 实际失效（所有用户共享一个 bucket）。
- **建议**: 文档中明确说明需要用 `WithKeyFunc` 配合可信代理头；或提供 `WithTrustedProxies` 选项。

#### P2-4 buffer 每请求无条件分配

- **文件**: `middleware/gzip/gzip.go:87`
- **问题**: `buffer: make([]byte, 0, minLength)` 在每个请求进入时分配，即使最终不压缩（路径/扩展名排除、客户端不支持 gzip 等情况已在外层过滤，但状态码 204/304 仍会分配再丢弃）。
- **建议**: 改用 lazy init：首次 `Write` 时分配 buffer，`WriteHeader` 204/304 时直接设 `shouldCompress=false` 跳过 buffer。

---

## 体量热点

| 文件 | 行数 | 是否需要拆分 |
|------|------|-------------|
| `middleware/jwt/jwt_test.go` | 542 | 可按功能分文件（middleware 测试 / token 生成测试） |
| `middleware/gzip/gzip_test.go` | 397 | 否，测试用例合理 |
| `middleware/cors/cors_test.go` | 395 | 否 |
| `middleware/gzip/gzip.go` | 264 | 否，但 `gzipResponseWriter` 逻辑可提取为独立文件 |
| `middleware/secure/secure.go` | 187 | 否 |
| `middleware/ratelimiter/ratelimiter.go` | 231 | 否 |

---

## 建议处理顺序

### 阶段一：P0（本周）
1. **ratelimiter 生命周期管理**：给 `New()` 加 `context.Context` 参数或导出 `Stop()` 方法，防止 goroutine 泄漏。

### 阶段二：P1（下次迭代）
2. **消除 panic**：`jwt.New()` 和 `bodylimit.New()` 改为返回错误或降级 handler。
3. **keyFunc 提升**：将 `jwt.go` 中 `keyFunc` 移到外层闭包，减少每请求堆分配。
4. **统一错误格式**：提取共享 `jsonResponse`，ratelimiter 与 jwt 使用相同结构。
5. **gzip writer 池清理**：Put 前 Reset 到 `io.Discard`。

### 阶段三：P2（技术债清理）
6. **gzip 三态 bool 重构**：用 `compressionDecided + shouldCompress` 两字段替代 `*bool`。
7. **`GenerateTokenWithDefaultClaims` 签名优化**：参数改为 `jwt.MapClaims`。
8. **ratelimiter 反代文档**：补充 `WithKeyFunc` 用法说明，或新增 `WithTrustedProxies`。
