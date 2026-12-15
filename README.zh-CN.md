# 对象存储管理器

简体中文 · [English](README.md)

一个轻量、快速的 S3 兼容对象存储桌面客户端，支持 AWS S3、Cloudflare R2、阿里云 OSS、
腾讯云 COS、MinIO，以及其他兼容 S3 协议的存储。

连接信息写在本机的配置文件里：不需要服务器、不需要账号、不需要登录，打开就能用。

![浅色主题下浏览 bucket](docs/screenshots/browse-light-zh-CN.png)

<p align="center">
  <img src="docs/screenshots/browse-dark-en.png" width="49%" alt="深色主题（英文界面）">
  <img src="docs/screenshots/task-done.png" width="49%" alt="任务面板">
</p>

## 功能

- **连接**：每个连接直接打开一个 bucket，可以指定起始目录，只有单个 bucket 或某个目录权限的 AK 也能用。可以在界面里添加、编辑、测试、复制连接，也可以手动编辑 YAML 配置文件。
- **浏览**：按文件夹方式浏览 bucket，支持面包屑导航、排序、筛选，大目录分页加载。
- **上传**：可通过对话框或拖拽上传文件和整个文件夹。大文件自动并行分片上传。遇到已存在的文件时，可以选择跳过已存在的、全部覆盖或取消。
- **下载**：可下载单个文件、多选项或整个文件夹。下载中途的半成品不会出现在目标位置，也不会覆盖本地已有文件。
- **管理**：删除文件和文件夹（递归删除）、新建文件夹、复制预签名链接（有效期 15 分钟到 7 天）。
- **预览**：直接在应用内预览图片和文本文件。
- 所有传输都作为后台任务运行，显示进度，可随时**取消**。
- **布局可调**：拖动连接列表和预览的边缘可以调整宽度，双击边缘恢复默认。
- **浅色 / 深色 / 跟随系统**三种主题；**简体中文 / 繁体中文 / English** 三种语言。
- 提供 **macOS（Intel 与 Apple 芯片）、Windows、Linux** 原生版本，体积约 10–20 MB。

## 支持的存储

所有存储都通过 S3 协议访问，`type` 只用来选择合适的默认值：

| `type`  | 服务 | 默认值与说明 |
|---------|------|--------------|
| `s3`    | AWS S3 | `endpoint` 可省略；region 默认 `us-east-1` |
| `r2`    | Cloudflare R2 | region 为 `auto`，path-style |
| `oss`   | 阿里云 OSS | region 从 endpoint 推断；只支持 virtual-hosted 风格 |
| `cos`   | 腾讯云 COS | region 从 endpoint 推断；bucket 名带 APPID，如 `name-1250000000` |
| `minio` | MinIO、SeaweedFS、Ceph RGW、Garage 等 | path-style |
| `other` | 其他 S3 兼容服务 | 自行设置 `region` 和 `path_style` |

## 安装

在 [Releases](../../releases) 页面下载对应系统的安装包。

| 系统 | 安装包 | 说明 |
|------|--------|------|
| macOS（Apple 芯片） | `osm-<版本>-darwin-arm64.zip` | 解压后拖进"应用程序"。应用未经 Apple 公证，第一次打开时请右键点击并选择"打开"，或执行 `xattr -dr com.apple.quarantine "/Applications/Object Storage Manager.app"`。 |
| macOS（Intel） | `osm-<版本>-darwin-amd64.zip` | 同上。 |
| Windows 10/11（x64） | `osm-<版本>-windows-amd64.exe` | 依赖系统自带的 WebView2。程序未签名，SmartScreen 可能提示一次，点击"更多信息 → 仍要运行"即可。 |
| Windows 11（ARM） | `osm-<版本>-windows-arm64.exe` | 同上。 |
| Debian 12+ / Ubuntu 22.04+ | `object-storage-manager_<版本>_amd64.deb`<br>`object-storage-manager_<版本>_arm64.deb` | 执行 `sudo apt install ./object-storage-manager_<版本>_<架构>.deb`，会自动安装依赖并添加应用菜单项。卸载：`sudo apt remove object-storage-manager`。 |
| 其他 Linux | `osm-<版本>-linux-amd64`<br>`osm-<版本>-linux-arm64` | 单个可执行文件。需要 GTK 3、WebKit2GTK 4.1 和 glibc 2.34 以上。下载后执行一次 `chmod +x`。 |

## 配置

每个连接对应**一个 bucket**，可以再指定一个起始目录。程序不会调用 ListBuckets，所以只有单个 bucket（甚至只有其中某个目录）权限的 AK 也能直接使用。

**在界面里配置**：点击"连接"旁的 **+** 添加连接；鼠标移到某个连接上，点击铅笔图标可以编辑、复制或删除。保存前可以点"测试连接"，用填写的 AK/SK 检查 bucket 和起始目录能否访问。编辑时 Secret 留空表示保持原值，已保存的密钥不会显示在界面上。

![连接编辑](docs/screenshots/conn-editor-zh-CN.png)

**直接编辑配置文件**：连接保存在一个 YAML 文件里，也可以手动编辑（点击"打开配置文件"会用文本编辑器打开，保存后点击"重新加载"）。在界面里修改时，只会改写对应的那一条连接，文件里的注释会保留。首次启动时，程序会在下面的位置生成一份带注释的模板：

| 系统 | 位置 |
|------|------|
| macOS | `~/Library/Application Support/osm/config.yaml` |
| Windows | `%AppData%\osm\config.yaml` |
| Linux | `~/.config/osm/config.yaml`（或 `$XDG_CONFIG_HOME/osm/config.yaml`） |

也可以通过环境变量 `OSM_CONFIG=/path/to/config.yaml` 指定其他位置。

```yaml
connections:
  - name: 生产环境 R2
    type: r2
    endpoint: https://<account_id>.r2.cloudflarestorage.com
    bucket: images
    access_key_id: "..."
    secret_access_key: "..."

  - name: OSS 上 A 组的日志
    type: oss
    endpoint: https://oss-cn-hangzhou.aliyuncs.com
    bucket: company-data
    prefix: team-a/logs          # 这个 AK 只能访问该目录
    access_key_id: "..."
    secret_access_key: "..."
```

| 字段 | 必填 | 说明 |
|------|------|------|
| `name` | 是 | 显示名称，不能重复 |
| `type` | 否 | 见上表，默认 `other` |
| `endpoint` | 除 `s3` 外必填 | `http(s)://` 开头的服务地址 |
| `region` | 否 | 按类型取默认值 |
| `bucket` | 是 | 这个连接打开的 bucket |
| `prefix` | 否 | 起始目录；浏览时不会跳出这个目录 |
| `access_key_id`、`secret_access_key` | 是 | 访问凭证 |
| `session_token` | 否 | 使用临时凭证时填写 |
| `path_style` | 否 | 强制使用 path-style（`true`）或 virtual-hosted（`false`） |

### 所需权限

只需要这一个 bucket 内的权限，程序不会列出所有 bucket，也不会修改 bucket 设置。

| 功能 | AWS S3 / MinIO / R2 | 阿里云 OSS | 腾讯云 COS |
|------|---------------------|-----------|-----------|
| 浏览文件夹、测试连接 | `s3:ListBucket` | `oss:ListObjects` | `cos:GetBucket` |
| 预览、下载、预签名链接 | `s3:GetObject` | `oss:GetObject` | `cos:GetObject`、`cos:HeadObject` |
| 上传、新建文件夹 | `s3:PutObject` | `oss:PutObject` | `cos:PutObject` 及分片上传相关权限 |
| 清理取消的大文件上传（可选） | `s3:AbortMultipartUpload` | `oss:AbortMultipartUpload` | `cos:AbortMultipartUpload` |
| 删除 | `s3:DeleteObject` | `oss:DeleteObject` | `cos:DeleteObject` |

没有"列出对象"权限时，界面无法显示文件夹内容，基本没法使用：程序会提示缺少哪个权限，此时只有上传还能用。申请权限时请把这个 bucket（或起始目录）的"列出对象"权限一起申请。

配置中出现未知字段时会直接报错，所以 `acess_key_id` 这类拼写错误会被明确指出，不会被悄悄忽略。界面偏好（主题、语言）保存在配置文件同目录的 `settings.json` 中。

> **安全提示**：凭证以明文保存在配置文件中，文件权限为 0600（仅当前用户可读）。请为该工具单独创建权限最小的 AK，不要把配置文件提交到代码仓库。任何拿到预签名链接的人，在有效期内都可以下载对应的文件。

## 快捷键

| 操作 | 快捷键 |
|------|--------|
| 打开文件夹 / 预览文件 | 双击 |
| 多选 / 连续选择 | Ctrl/⌘ + 点击、Shift + 点击 |
| 全选 | Ctrl/⌘ + A |
| 筛选已加载的条目 | Ctrl/⌘ + F |
| 刷新 | F5、Ctrl/⌘ + R |
| 返回上一级 | Backspace |
| 删除所选 | Delete、⌘ + Backspace |
| 确认 / 关闭弹窗 | Enter / Esc |

## 从源码构建

需要 Go 1.27 或更高版本，以及 [Wails](https://wails.io) CLI v2.17.2。前端是纯 HTML、CSS 和 JavaScript（Alpine.js 已直接放在仓库里），没有前端构建步骤，不需要 Node.js。

```sh
go install github.com/wailsapp/wails/v2/cmd/wails@v2.17.2
wails dev                                   # 开发模式，修改后自动刷新
scripts/build.sh                            # 打包到 dist/
```

- **macOS**：执行 `scripts/build.sh darwin`，同时构建 Intel 和 Apple 芯片两个版本（需要先安装 Xcode 命令行工具）。
- **Windows**：可以在 macOS 或 Linux 上交叉编译（`scripts/build.sh windows`）。
- **Linux**：需要安装 `libgtk-3-dev` 和 `libwebkit2gtk-4.1-dev`，并加上 `-tags webkit2_41` 构建标签。

本机没有装 Go 也没关系：所有脚本都可以改用一个装好完整工具链的 Docker 镜像。`scripts/dev.sh <命令>` 会在镜像里执行任意命令；在 Linux 上执行 `scripts/build.sh`，就是通过这个镜像产出 Linux 和 Windows 安装包。
macOS 安装包只能在 Mac 上构建。GitHub Actions 工作流（[`.github/workflows/build.yml`](.github/workflows/build.yml)）会在每次推送时构建全部安装包（macOS、Windows、Linux，各含 x86-64 和 ARM64）；推送 `v*` 标签时，还会把它们附到新建的 Release 上。

## 开发

```sh
scripts/test.sh                 # 全部测试：单元、集成、界面（自动在 Docker 中启动 SeaweedFS 作为 S3 服务）
scripts/dev.sh go test ./...    # 只跑单元测试
scripts/build.sh linux && scripts/gui-smoke.sh /tmp/shots   # 在虚拟显示器（Xvfb）中运行真实应用并截图
```

目录结构见 [README.md](README.md#development)。提交 Pull Request 之前，请先阅读 [CONTRIBUTING.md](CONTRIBUTING.md)。

## 已知限制

- 暂不支持重命名和移动（S3 本身没有重命名操作，只能先复制再删除）。
- 筛选框只在当前文件夹已加载的条目中查找。
- 文本预览只支持 UTF-8 编码，其他编码的文件会提示无法预览。
- 删除非常大的文件夹时，需要先列出其中的全部对象，会花一些时间。

## 许可证

本项目以 [MIT](LICENSE) 许可证发布。第三方组件及其许可证见 [THIRD_PARTY_NOTICES.txt](THIRD_PARTY_NOTICES.txt)。
