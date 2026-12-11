# OpenJDK 插件

安装 Microsoft Build of OpenJDK 11.0.33.1（Linux x64，glibc），配置 `JAVA_HOME` 与全局命令软链。

## 内容

- `files/microsoft-jdk-11.0.33.1-linux-x64.tar.gz`：官方完整 JDK 包，SHA256 `aadc35414317a23db3827b284a5865fd74ec662f26c1f94f200136d9fc9248e3`
- `files/microsoft-jdk-debugsymbols-11.0.33.1-linux-x64.tar.gz`：用户提供的调试符号包，保留供排障使用，不参与安装
- `files/microsoft-jdk-11.0.33.1-linux-x64.tar.gz.sha256sum.txt`：官方摘要文件

## 安装行为

1. 分发并校验 JDK tarball 到 `/tmp/mwdeploy/openjdk/`。
2. 解压到 `installDir`（默认 `/opt/openjdk`），`stripComponents: 1`，无需编译。
3. 在 `configDir`（默认 `/etc/opt/openjdk`）生成 `openjdk.sh`，软链到 `/etc/profile.d/mwdeploy-openjdk.sh`。
4. 可选在 `/usr/local/bin` 创建 `java`、`javac`、`jar`、`jps`、`jstack`、`jcmd` 软链。
5. `verify` 阶段执行 `java -version`、`javac -version` 与环境脚本加载检查。

该插件无守护进程，不监听端口；`cluster` 阶段仅占位。

## 兼容系统

- RHEL 家族 7 / 8 / 9（含 Rocky、AlmaLinux、CentOS）
- Debian/Ubuntu 20.04 / 22.04 / 24.04
- x86_64（amd64）

## 校验

```bash
mwdeploy plugin validate ./examples/plugins/openjdk
cd examples/plugins/openjdk && sha256sum -c checksums.txt
```
