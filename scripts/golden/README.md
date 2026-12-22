# Golden 生成流程

本目录的生成器固定使用原版 backend commit `db2bea4c84e7b14a73b8af9ab91f8500e4ac2d0b`。当前只包含 `minimal-v1` 一个最小示例，完整样本集属于 TASKS 第 34 项。

## 重新生成

原版参考目录必须存在且 `git rev-parse HEAD` 等于固定完整 hash。Node 依赖必须安装在参考目录之外；当前环境使用 `/tmp/subforge-golden-deps/node_modules`：

```sh
mkdir -p /tmp/subforge-golden-deps
cp /data/reference/backend/backend/package.json /tmp/subforge-golden-deps/package.json
pnpm install --dir /tmp/subforge-golden-deps --ignore-scripts --no-frozen-lockfile
NODE_PATH=/tmp/subforge-golden-deps/node_modules node scripts/golden/generate.js
```

生成器在任何写入前校验参考 HEAD 和样本脱敏规则。输出先写入临时目录，全部成功后才替换 `testdata/golden/minimal-v1/` 中的四个输出文件。HEAD 不匹配、样本含非虚构域名/IP 或 producer 失败时不会更新 golden。

## 样本和格式

样本定义位于 `testdata/golden/minimal-v1/sample.json`，输入使用原版 producer 的 proxy 对象格式，当前覆盖 `ss` 和 `vless` 两种协议。凭据是虚构占位值；服务器、SNI、Host、address、URL 只能使用 `example.com`、`example.net`、`example.org`、`example.invalid` 及其子域名，禁止 IPv4/IPv6 字面量和任何真实订阅内容。

`clash.yaml` 是原版 `Clash` producer 的输出。`v2rayn.txt` 是原版 `URI` producer 输出的 UTF-8 URI 行再做标准 Base64 编码，便于作为 V2rayN 订阅输入。每个 golden 旁边都有同名 `.json` 元数据，至少记录：完整原版 commit、样本 id/version、producer 名称和参数、脱敏规则、UTC 生成时间。

新增样本时建立新的 `testdata/golden/<sample-version>/` 目录，放入 `sample.json` 和对应的输出/元数据；不要覆盖旧样本来隐藏差异。更新 golden 必须在审查说明中写明原版版本、输入样本版本、producer 参数和元数据变化。生成后运行：

```sh
go test ./...
```

元数据和文件格式校验不依赖参考仓库，因此 CI 即使没有 `/data/reference/backend` 也能运行；只有重新生成 golden 时才需要参考仓库和外部 Node 依赖。
