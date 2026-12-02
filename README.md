# agent-env

单一 Go 二进制工具，按 repo 声明环境，一条命令恢复 coding agent 的 skills 与 MCP 配置。类似 `mise`/`asdf` 管理工具版本的思路，这里管理的是 agent 的能力集：

- **skills**：哪些 skill 源安装到本 repo 或全局
- **MCP**：哪些 MCP server 注册到本 repo 的各个 agent，以及全局 server

一个二进制、两个域、一份配置：

- 全局配置 `config.toml`（`[[installs]]` + `[[servers]]`）由 chezmoi 直接管理为真实文件 `~/.config/agent-env/config.toml`；本 repo 只保留样例 `config.example.toml`。
- 每个 repo 用 `.agent-env.toml` 声明自己启用的 profiles / names / agents，也可以直接定义项目专属的 skills / MCP。
- `config.toml` 里的 `${VAR}` 从 `~/.config/agent-env/secrets.toml`（chezmoi private，不进 repo）或环境变量解析；dry-run 对 secrets 值脱敏。

## 安装

推荐用一键安装脚本，它下载对应平台的 Release tarball、校验 sha256 并安装到 `~/.local/bin`（二进制由安装器拥有）：

```sh
curl -fsSL https://raw.githubusercontent.com/yanickxia/agent-env/master/install.zsh | zsh
```

其他方式：

1. **clone 后本地安装**：

   ```sh
   git clone https://github.com/yanickxia/agent-env ~/codes/mine/agent-env
   cd ~/codes/mine/agent-env && zsh install.zsh install
   ```

   指定版本/目录：`zsh install.zsh install --version v0.1.0 --bin-dir /tmp/bin`。脚本只依赖 `curl`/`tar`/`shasum`，支持 `darwin`/`linux` × `amd64`/`arm64`。

2. **`go install`**（需 Go 1.25+）：

   ```sh
   go install github.com/yanickxia/agent-env@latest
   ```

3. **手动下载 Release / 源码构建**：
   - GitHub Release 页下载 `agent-env_<os>_<arch>.tar.gz`（内含二进制与 `README.md`），并附 `.sha256` 校验文件。
   - 源码构建：`go build -o bin/agent-env ./cmd/agent-env`（gitignored 产物）。

**卸载**：

```sh
zsh install.zsh uninstall                 # 默认移除 ~/.local/bin/agent-env
zsh install.zsh uninstall --bin-dir DIR   # 或指定目录
```

## 升级

日常升级用 `agent-env update`（`install.zsh` 仍是首次 bootstrap 安装）：

```sh
agent-env update                 # 安装最新 release，原子替换自身
agent-env update --version v0.3.0
```

- 已是最新 → `already up to date (vX.Y.Z)`（exit 0）；成功 → `updated vOLD → vNEW`。
- 下载 release 的 `agent-env_<os>_<arch>.tar.gz` 并校验 sha256，失败拒绝安装；替换失败会提示改用 `zsh install.zsh install`。
- `dev` 构建也可运行 update（会用最新 release 覆盖 dev 构建并注明）。

**启动自动检查**（异步、best-effort）：发现新版本时在 **stderr** 打一行
`agent-env: vX.Y.Z is available (current: vOLD); run 'agent-env update' to upgrade`。
只写 stderr，**绝不污染 stdout**（`agent-env mcp upsert-stdin` 的管道输出保持纯净）。检查通过
`releases/latest` 的 302 `Location` 解析版本，不调用 GitHub API。

频控与缓存：

- 缓存：`$XDG_CACHE_HOME/agent-env/update-check.json`（默认 `~/.cache/agent-env/update-check.json`），字段 `{latest, checked_at, notified_at}`。
- TTL 24h：24h 内直接用缓存不发请求；提示也 24h 最多一次（同版本），chezmoi apply 多次调用 agent-env 不会刷屏。
- 跳过：`dev`（非 semver）构建、`AGENT_ENV_NO_UPDATE_CHECK=1|true`、以及 `agent-env update` 命令自身。
- 网络失败/超时（2s）→ 全静默。

## Bootstrap

```sh
# 1. 安装二进制（安装器拥有 ~/.local/bin/agent-env）
curl -fsSL https://raw.githubusercontent.com/yanickxia/agent-env/master/install.zsh | zsh

# 2. 检出内容源头，接线配置与钩子
git clone https://github.com/yanickxia/agent-env ~/codes/mine/agent-env
chezmoi apply
```

`chezmoi apply` 会：生成真实文件 `~/.config/agent-env/config.toml`（源：chezmoi `dot_config/agent-env/config.toml`）、写 `~/.config/agent-env/secrets.toml`（chezmoi private），并跑全局同步钩子。二进制 `~/.local/bin/agent-env` 由安装器（`install.zsh`）拥有；91/92 钩子按 PATH → `~/.local/bin/agent-env` 查找它。

## 快速开始

在一个新 clone 的 repo 里：

```sh
# 1. 声明这个 repo 需要的 profiles（写入 <repo>/.agent-env.toml）
agent-env init base ark-mlops --agent codex,opencode

# 2. 一次跑两个域：先 skills，再 MCP（当前上下文装"全局 + 已选 repo 级"）
agent-env apply --non-interactive

# 也可以只跑单个域
agent-env skills apply --non-interactive
agent-env mcp apply --non-interactive
```

`--apply` 可以把第 1、2 步合并：`agent-env init base ark-mlops --apply`。

想先看会做什么：

```sh
agent-env dry-run                          # 两个域都会打印将执行的命令/将写入的配置块
agent-env skills resolve                   # 当前 repo 最终会安装的 repo 级 skills 条目
agent-env skills status                    # 当前 repo 的 stamp 状态
agent-env mcp dry-run                      # MCP 会写入哪些配置
```

远端 skills 的下载来源会跨项目复用：首次 apply 填充缓存，之后即使带 `--force` 也从缓存重装。需要获取上游新内容时，显式更新再安装：

```sh
agent-env cache update                    # 更新所有已缓存来源，不安装
agent-env apply -y                        # 在当前项目安装更新后的内容
```

缓存不会改变原有的安装范围或 `copy` / `symlink` 模式。项目独立副本、本地来源的用法见[安装模式与项目独立副本](#安装模式与项目独立副本)，缓存目录和查看命令见[查看缓存内容](#查看缓存内容)。

## 命令树

```text
agent-env [--version|version]                 # 无参数打印 help
agent-env apply    [...]                      # all-in-one：先 skills 再 MCP
agent-env dry-run  [...]                      # all-in-one dry-run
agent-env skills ...                          # skills 域
agent-env mcp ...                             # MCP 域
agent-env ls [...]                            # 只读：按 provider 列出实装的 skills/MCP
agent-env init PROFILE... [--name N]... [--agent A]... [--apply] [--dry-run]
agent-env skills|mcp add NAME... [--dry-run]  # 按名单条安装（记录 + 安装，见「按名安装（add）」）
agent-env cache update [SOURCE...] [--dry-run] # 显式更新来源缓存；不安装
agent-env cache clean                         # 本地迁移旧缓存并清理残留；保留当前 skills
```

顶层 `apply` / `dry-run` 只接受两域**共享**的 flags：

```sh
agent-env apply    [--agent A]... [--profile P]... [--profiles a,b] [--non-interactive] [--skip-unchanged] [--force] [--prune] [--no-repo] [--allow-hooks]
agent-env dry-run  [同上 flags]
```

- 语义：先跑 skills、再跑 MCP，**两者都执行**（即使第一个失败也继续第二个）；输出以 `=== skills ===` / `=== mcp ===` 分隔；最终 exit code = 任一非零则非零。
- `--skip-unchanged`/`--force`/`--prune`/`--allow-hooks` 只传给 skills，MCP 忽略（MCP 的托管区域每次 apply 都整体重写，天然一致，无需 prune）。
- `--skill` / `--name` 等域专属 flag 不在顶层定义，cobra 会将其视为未知 flag 拒绝；需要时用对应的 `skills` / `mcp` 子命令。
- `apply` 必须带 `--non-interactive`（未提供交互选择）。
- `--no-repo` 表示**无 repo 上下文**：跳过 `.agent-env.toml` 逐级发现（也不读 `AGENT_ENV_REPO_CONFIG`/显式路径），只装全局条目，静默排除 repo 级条目（不打印跳过提示）；与 `--profile`/`--profiles` 互斥。chezmoi 全局钩子从 `$HOME` 运行时使用它，避免祖先目录意外出现 `.agent-env.toml` 时把 repo 级条目装进全局。
- 所有过滤器 flag 都支持**重复传递**与**逗号分隔**（`--agent codex,opencode`）。

### skills

```sh
agent-env skills apply    [--agent A]... [--skill S]... [--skills a,b] [--profile P]... [--profiles a,b] [--non-interactive] [--skip-unchanged] [--force] [--prune] [--no-repo] [--allow-hooks]
agent-env skills dry-run  [同上 flags]
agent-env skills list                     # 打印 config.toml 原文
agent-env skills profiles                 # 列出可声明的 profiles（排序去重，排除保留字 global；无则 rc=1）
agent-env skills resolve  [--agent A]... [--profile P]...    # 只读：当前 repo 会安装的 repo 级条目
agent-env skills status   [--agent A]... [--profile P]...    # 只读：repo 级 project stamp 状态
agent-env skills add NAME... [--dry-run]                     # 记录 + 安装（见「按名安装（add）」）
```

- 全局条目（profiles 含 `global`）由 chezmoi 91 钩子自动同步（全局 config 变化触发 `cd $HOME && agent-env skills apply --non-interactive --skip-unchanged`）。
- 全局清单里的 repo 级条目需由 profiles 或 names 选择；没有 `.agent-env.toml` 也没有 `--profile` 时跳过并提示。直接写在 `.agent-env.toml` 的内联条目则自动启用，无需额外选择。
- 全局条目的 `[user]` stamp 在**每次** apply/dry-run 都参与判定：匹配即跳过（打印 `# skip (unchanged): ... [user]`），未过滤的完整 apply 安装成功后写入，因此裸 `agent-env apply` 不会重跑已同步的全局条目。`--skip-unchanged` 现在只额外控制 **repo 级条目**的 `project` stamp（传了才读写），且只用于完整运行（与 `--agent`/`--skill` 组合报错；dry-run 永不写 stamp）。完整的 `--prune` apply 也会为成功安装的 repo 级条目写入 ownership stamp，供活跃 source 内的单 skill 清理使用。被 `--agent`/`--skill`/`--skills` 收窄的运行仍用全局 stamp 判定跳过，但安装后不写 stamp（签名描述声明的形状，而非收窄后的实际安装集）。
- `--no-repo` 只用于 apply/dry-run：跳过 repo 发现、只装全局条目、静默排除 repo 级条目，且与 `--profile` 互斥；`list`/`profiles`/`resolve`/`status` 拒绝该 flag。chezmoi 91 钩子从 `$HOME` 运行、没有 repo 上下文，可用它显式声明这一点。
- **`--force` 中断恢复**：强制重装所有活跃条目，忽略 stamp 判定——用于“安装中途退出导致 store 与 stamp 不一致”的自愈（例如 store 缺文件但 state.tsv 仍标记已装）。`--force` 优先于 `--skip-unchanged`（同传时 force 生效，不报错），可与 `--skill`/`--agent` 组合只重装子集。全局 stamp 在完整 apply 后写回；repo 级 project stamp 由 `--skip-unchanged` 或完整 `--prune` 写回，单独 `--force` 不会补写。MCP 无 stamp、天然幂等，`--force` 对其为 no-op。
- **`--prune` 强制一致**：apply/dry-run 末尾清理两类已托管内容：整个 source 已不再活跃（配置删除条目、改 profile、改 repo 选择），以及 source 仍活跃但 `skills = ["*"]` 中的某个 skill 已从源头删除。作用域与 `--force` 对齐——repo run 只处理 `project:<repo_root>` stamp（删 `<repo>/.agents/skills/<skill>/`，并顺带删指向它的 `<repo>/.claude/skills/<skill>` symlink）；`--no-repo`（或从 `$HOME` 运行）只处理 `user` stamp（删 `~/.agents/skills/<skill>/`）。判定与删除规则：
  - 只处理**有 stamp 的 source**：lock（repo run 用 `<repo>/skills-lock.json`，全局用 `~/.agents/.skill-lock.json`）反查该 source 装过哪些 skill；**lock 里有、stamp 里没有的 source = 手工 `npx skills add`，一律不碰**。完整的 `--prune` apply 会在成功安装后补写 project stamp，但 active-source 删除只使用**本轮开始前已经存在**的 stamp：首轮只建立后续 ownership，不会追溯删除历史手工副本，第二轮起才可清理。dry-run 不写，因此只能依据已有 stamp 预览。
  - 活跃 wildcard 的单 skill 清理只在**所有活跃 wildcard source 都能完成本地发现**时执行：本地目录直接读取，远端来源在只读 lease 下读取已有缓存，不为 prune 额外下载或创建缓存。缓存缺失、lease 冲突、插件显式路径、`skills.sh.json`、任一 SKILL.md frontmatter 无法可靠解析或发现结果不完整时打印 `active-source prune skipped`，并同时阻止退役 source 的目录删除，避免误伤同名 skill。
  - 同名保护：若另一个**活跃** source 也提供同名 skill，保留目录（退役 source 的 stamp 照删）。wildcard source 的同名判断使用实际发现结果，不只看 lock 的单条 source 映射。
  - lock 无该 source 记录（从未记录 / 被清过 / 文件不存在）→ 只删 stamp 行，目录无法可靠定位则不删。
  - lock 文件仍属 skills CLI；agent-env 只删除本次实际清理且 source 仍匹配的记录，保留其他 skill、`computedHash`、`dismissed` 等字段，dry-run 不改 lock。所有真实 agent-env skills apply（不只 `--prune`）共用同一 scope mutex；删除前会重新核对 ownership 并先隔离目录，写回时基于最新 lock 并检测并发变化。外部手工 `npx skills` 不参与这套互斥协议，不应与 `--prune` 并发执行。
  - `dry-run --prune` 只打印 `would prune: ...` 清单，不删目录、不动 stamp 或 lock；实跑打印 `pruned: ...` + 汇总；无过期时打印 `nothing to prune`。`--prune` 与 `--force` 可组合（force 重装活跃集 + prune 清理过期集）。剪枝后仍以完整清单的活跃集为准：`--agent`/`--skill` 只收窄安装集，不会让未重装的活跃条目被误判为过期而删除。
- **`--allow-hooks` 执行内联 post_install**：`.agent-env.toml`（含祖先目录）里声明的 `post_install` 默认跳过并提示，加此 flag 才执行；全局清单的 hook 不受影响。详见「post_install：补装依赖 CLI」。
- 只读命令 `resolve`/`status` 需要 repo 配置或 `--profile`，且拒绝 `--skill`/`--skills`、`--skip-unchanged`、`--force`、`--prune`、`--allow-hooks`；`profiles`/`list` 拒绝一切过滤器。
- `list` 只读 `[[installs]]`，忽略 `[[servers]]`。

#### 分发机制（npx skills）

skills 的实际安装委托给 [vercel-labs/skills](https://github.com/vercel-labs/skills) 的 `npx skills`：agent-env 按 repo/profile 选出条目，先将远端来源存入本机共享缓存，再把缓存的本地目录交给安装器。`source` 接受 GitHub 简写（`owner/repo`）、完整 URL、GitLab/Azure 等任意 git URL（含 `git@...`）、本地路径，以及直接下载 URL。

- **支持哪些 agent**：`agents` 中的名字原样传给 `npx skills add ... -a <agent>`，可选集合就是 vercel-labs/skills 的 available-agents（80+，含 `claude-code`、`codex`、`opencode`、`trae`、`trae-cn`、`pi` 等；`*` 表示全部）。例外：`aiden` 不走 npx，改由 `aiden skills add` 安装。当前 `config.toml` 实际只声明 `claude-code` / `codex` / `opencode`。
- **装到哪里**：全局（profiles 含 `global`）追加 `-g`，装进各 agent 的全局 skills 目录（`claude-code` → `~/.claude/skills/`、`codex` → `~/.codex/skills/`、`opencode` → `~/.config/opencode/skills/`、`pi` → `~/.pi/agent/skills/` 等，逐 agent 不同）；repo 级（profiles 不含 `global`）不加 `-g`，在 repo 根目录安装（`claude-code` → `.claude/skills/`，`codex` / `opencode` → `.agents/skills/`）。
- **什么模式**：默认 symlink——各 agent 目录 symlink 到统一 skills store；`mode = "copy"` 追加 `--copy`，为每个 agent 复制独立副本。
- **特例**：当 `~/.claude/skills` 本身已 symlink 到统一 skills store 时，运行时跳过 `-a claude-code` 并打印提示（claude 直接读 store）。

#### 安装模式与项目独立副本

**下载缓存、安装范围、安装模式是三个独立设置**：`~/.cache/agent-env` 保存来源文件；`profiles` / 内联定义决定条目安装到全局还是项目；`mode` 决定落盘时复制文件还是创建 agent 链接。增加共享下载缓存后，原有的项目安装和 `copy` 模式继续保留。

| 用法 | 安装位置与行为 |
|---|---|
| 项目条目，`mode = "symlink"`（默认） | 内容安装到该项目的 `.agents/skills` 等本地 store，再链接到需要链接的 agent 目录；不依赖 `~/.agents/skills` 的全局安装 |
| 项目条目，`mode = "copy"` | 直接复制到该项目各 agent 的目标目录，不为 skill 创建链接；codex / opencode 的目标是 `.agents/skills`，claude-code 的目标是 `.claude/skills` |
| 全局条目，profiles 含 `global` | 安装到用户级目录；`mode = "copy"` 仍是全局安装，只改变复制方式 |
| 本地 `source = "./skills"` / `"../skills"` / 绝对路径 | 直接读取本地来源，不填充下载缓存；仍可选择项目级 `copy` / `symlink` |

**项目内使用独立副本**：在项目的 `.agent-env.toml` 直接声明条目，不必写入全局清单：

```toml
agents = ["codex", "opencode"]

[[installs]]
name = "project-skills"
source = "owner/repo"
skills = ["*"]
mode = "copy"
```

```sh
agent-env skills dry-run -y                # 该项目条目的命令带 --copy，不带 -g
agent-env skills apply -y                  # 安装该项目的独立副本
agent-env skills apply -y --force          # 从缓存重装该项目副本，不刷新远端
```

该条目仍可复用共享下载缓存，但文件落在 `<repo>/.agents/skills/<skill>/`，不链接到全局安装 store；不同项目各有自己的副本。codex 和 opencode 使用同一个项目目标目录，因此两者仍共享该项目副本。更改或清理下载缓存不会直接改动已安装副本，获取新内容后需要再次 apply。

**本地项目条目，不使用共享下载缓存或全局安装 store**：将上面示例的 `source` 改为 `"./skills"`，把 skills 放在项目的 `skills/<skill>/SKILL.md` 中即可。相对路径以声明它的 `.agent-env.toml` 所在目录为基准；apply 直接从本地读取并复制到项目目录，保留原来的本地安装方式。

`mode` 可写在全局清单的单个 `[[installs]]` 或项目的内联 `[[installs]]` 中。`.agent-env.toml` 顶层 `mode = "copy"` 只为该目录的内联条目提供默认值；从全局清单按 profiles / names 选择的条目，沿用其自己的 `mode`。全局清单中 profiles 含 `global` 的其他条目仍按原规则安装，项目独立副本不会替换它们。

#### 本地集中仓库与显式更新

```sh
agent-env apply -y --force                 # 缓存没有才下载；已有缓存直接重装
agent-env cache update                    # 刷新所有已缓存来源，不安装
agent-env cache update owner/repo          # 只刷新指定来源；没有缓存时也可预下载
agent-env cache update --dry-run           # 只列出将刷新的来源
agent-env cache clean                     # 本地迁移旧缓存，清理临时下载与旧副本
agent-env apply -y                         # 把刷新后的内容安装到当前项目
```

- **跨项目共享**：默认仓库位于 `~/.cache/agent-env`；设置了 `XDG_CACHE_HOME` 时使用 `$XDG_CACHE_HOME/agent-env`，`AGENT_ENV_CACHE_DIR` 可指定路径。每个规范化来源（仓库 URL、ref、子目录）独立保存一份 skills；GitHub 简写与等价 HTTPS URL 共用缓存。`#branch` / `#tag` 和 GitHub/GitLab 的 tree URL 可选择版本与子目录。
- **只缓存 skills**：对外目录是 `sources/<repo-id>/skills/<skill>/`。填充缓存通过 `npx skills add --copy --skill '*'` 提取技能，保留 SKILL.md 和配套脚本/资源，不保存整个仓库或 `.git`。安装器及 Git 回退均只做 `--depth 1` 的浅克隆；临时下载放在受控工作目录，成功或失败后清理，中断残留在下次运行或 `cache clean` 时清理。内部只保留一份当前内容，更新时暂存新内容、原子切换，随后删除旧副本。
- **apply 不更新来源**：远端来源命中缓存后，只读本地快照，不执行 git fetch / 远端版本检查。`--force` 只控制重装，仍使用缓存；不受 `--skip-unchanged`、全局/项目作用域与 `mode = "copy"` / `"symlink"` 的影响。本地目录不复制进仓库，仍直接使用当前内容。
- **安装器依赖**：填充缓存需要 node/npx，最后向 aiden 安装时用其自身 CLI；npm 设置 `prefer-offline` 优先复用已有安装器缓存，缺少安装器包时仍会下载。Git 来源的首次下载需要 git，缓存命中后不调用 git。普通 SKILL.md / ZIP / tar.gz URL 先下载或解压，再由 skills 安装器提取技能；well-known 等提供方也通过安装器缓存。
- **更新与安装分开**：`cache update` 无参数时刷新所有已缓存的来源，不依赖当前项目配置；可传多个 SOURCE。认证沿用当前环境和 Git 配置。更新前先通过 `git ls-remote`（Git 来源）或 `HEAD` 的 `ETag` / `Last-Modified`（直接下载 URL）探测上游版本；与缓存记录一致时直接跳过下载并打印 `# cache unchanged`，只有实际更新内容才打印 `# cache updated`。无法取得上游版本或探测失败时回退到完整更新，不会因优化而漏掉变更。旧缓存首次补充上游版本记录时会完整更新一次，之后相同版本即可跳过。新内容替换当前 skills，下一次 apply 的 stamp 会识别缓存版本变化，已同步的全局条目和启用了 `--skip-unchanged` 的项目条目也会重装。现有 `agent-env update` 仍只升级二进制。
- **失败与并发**：技能提取完成后才替换当前缓存；更新失败返回非零并保留原内容，其他来源继续更新。同一来源通过操作系统文件锁串行化，安装期间也持锁，更新和清理会等待复制完成。Ctrl-C 或强制终止后锁自动释放；`.lockfile` 留在磁盘上不表示仍被锁定，不要手工删除它。旧 `.lock` 目录不会阻止新版重试。`prune` 通过缓存路径中的来源标识追踪旧 lock，因此无需保留历史副本。
- **旧缓存迁移与清理**：旧版的完整仓库缓存会直接从本地提取 skills，成功后删除所有旧 snapshots、`.git` 和原仓库内容，不检查远端。`agent-env cache clean` 可一次迁移全部现有缓存并清理中断残留；普通 apply 也会在使用旧缓存时迁移。
- **只读与来源追踪**：dry-run 不下载、不写缓存；命中时打印实际本地安装命令，未命中时打印原来源命令作为预览（apply 下载后会替换来源参数）。stamp 的 source 键仍为配置中的原来源；`prune` / `ls` 可识别 skills CLI lock 中的缓存路径。prune 只删除本次实际清理且 source 仍匹配的 lock 记录，不改写其他安装器字段。

#### 查看缓存内容

默认目录结构如下（设置了 `XDG_CACHE_HOME` 或 `AGENT_ENV_CACHE_DIR` 时，使用对应路径）：

```text
~/.cache/agent-env/
├── update-check.json                     # agent-env 二进制升级检查缓存
└── sources/
    └── <repo-id>/                        # 按仓库 URL / ref / 子目录生成的来源 ID
        ├── .lockfile                     # 操作系统并发锁文件
        ├── .data-<current>/              # 只保留当前一份内容
        │   ├── .agent-env-source.json    # 来源、缓存版本等元数据
        │   └── <skill>/
        │       ├── SKILL.md
        │       ├── scripts/              # 若技能附带脚本
        │       └── references/           # 若技能附带参考资料
        └── skills -> .data-<current>     # 对外访问入口
```

在 `~/.cache/agent-env` 执行 `ls` 只会看到 `sources` 等顶层条目；具体 skills 在每个来源的 `skills/` 下面：

```sh
ls -la ~/.cache/agent-env/sources          # 查看来源目录
ls -ld ~/.cache/agent-env/sources/*/skills # 查看每个来源的当前入口
find -L ~/.cache/agent-env/sources/*/skills -name SKILL.md | head -20
```

缓存保存来源中可发现的全部 skills，apply 再按配置的 `skills` / profiles / names 选择安装。目录里不保存 `.git` 或历史快照；`.data-<current>` 是当前内容，不是需要保留的历史版本。

### ls

```sh
agent-env ls [--provider codex|claude-code|opencode]... [--declared] [--no-repo]
```

只读盘点：每个 provider **当前实际装了什么**（skills 目录条目 + MCP 配置里的 server），
与 `apply` 的门禁语义完全一致，按「repo / global」两个 scope 分节输出：

```text
Codex (repo):
  skills:
    bytedcli
  mcp:
    repo-server
Codex (global):
  skills:
    paseo
  mcp:
    hindsight
```

- **providers**：`codex` / `claude-code`（别名 `claude`）/ `opencode`；`--provider` 可重复、
  逗号分隔，缺省列出全部三家。
- **skills** 判定「已实装」＝该 provider 的 skills 目录下条目含 `SKILL.md`（跟随 symlink，
  所以 store 布局与 per-agent link 都算）。目录映射与 apply 一致：全局 `~/.codex/skills/`、
  `~/.claude/skills/`、`~/.config/opencode/skills/`；repo 级 `.agents/skills/`（codex/opencode
  共用）与 `.claude/skills/`。
- **mcp** 判定「已注册」：codex / opencode 只数 **agent-env managed marker 块**内的条目
  （手工写在块外的 server 不算——那是用户自己的地盘）；claude-code 数 `mcpServers` 对象的
  全部键（全局 `~/.claude.json` 的 `mcpServers` 由 agent-env 整体接管；repo 级读
  `<repo>/.mcp.json`，即 `claude mcp add --scope project` 的落盘文件）。
- **`--declared`**：把「配置声明了、但当前上下文尚未安装」的条目也列出，并给已装条目加注：
  - `name  (not installed)`：当前 repo 选择（profiles/names 门禁 + repo agents 收窄）会装、
    但磁盘上还没有；
  - `name  (no active declaration)`：磁盘上有、但当前上下文的声明集不含它（残留/手工装）；
  - `name  (wildcard source)`：来自 `skills = ["*"]` 的源（具体 skill 名经 skills CLI 的
    lock 文件反查）。
  与 `skills resolve` / `mcp` 门禁同一套规则：全局条目无条件、repo 级按交集、游离条目仅
  `names` 点名、repo `agents` 只收窄 repo 级。
- **`--no-repo`**：只看全局 scope（与 `apply --no-repo` 同义）。
- 空节自动省略；`~/.claude/skills` 是 store symlink 时打印与 apply 相同的提示到 stderr。

### mcp

```sh
agent-env mcp apply       [--agent A]... [--name N]... [--names a,b] [--profile P]... [--profiles a,b] [--non-interactive] [--no-repo]
agent-env mcp dry-run     [同上 flags]
agent-env mcp list                        # 打印 config.toml 原文
agent-env mcp profiles                    # 列出可声明的 profiles（排除 global）
agent-env mcp upsert-stdin --agent AGENT  # stdin→stdout：插入/替换该 agent 的全局 marker 块（chezmoi modify_ 专用）
agent-env mcp add NAME... [--dry-run]     # 记录 + 同步（见「按名安装（add）」）
```

写入目标（幂等重新 apply；marker 块替换或整体管理，重复运行结果一致）：

| `agents` 中的名字 | 全局目标（profiles 含 `global`） | repo 级目标 | 格式 |
|---|---|---|---|
| `codex` | `~/.codex/config.toml` | `<repo>/.codex/config.toml` | TOML `[mcp_servers.*]` marker 块 |
| `claude-code` | patch `~/.claude.json` 顶层 `mcpServers`（其余运行时键原样保留） | `claude mcp add` CLI（repo 级） | JSON |
| `trae` / `trae-cn` | `~/.trae/traecli.yaml` | `<repo>/.trae/traecli.yaml` | YAML `mcp_servers` marker 块 |
| `opencode` | `~/.config/opencode/opencode.jsonc` | `<repo>/.opencode/opencode.jsonc` | JSONC `"mcp"` 对象（`local`/`remote`） |
| `aiden` | `aiden mcp add -s global` CLI | `aiden mcp add -s project` CLI | CLI |
| `pi` | `~/.pi/agent/mcp.json` | `<repo>/.pi/mcp.json` | JSON `mcpServers` |
| `omp`（oh-my-pi） | `~/.omp/agent/mcp.json` | `<repo>/.omp/mcp.json` | JSON `mcpServers` |

> MCP 域的 claude 规范名是 `claude-code`（旧写法 `claude` 仍被接受并自动归一）；`trae-cn` 与 `trae` 共用同一份 `traecli.yaml`。

- 全局 codex/trae/opencode 由 chezmoi `modify_` 脚本在 apply 内直接算出最终内容：渲染 base 后 pipe 给 `agent-env mcp upsert-stdin --agent X`（与全局 apply 共享同一渲染核心，字节级一致），chezmoi 自己写文件，无外部 writer、无 drift。
- `--no-repo` 只用于 apply/dry-run：跳过 repo 发现、只装全局条目、静默排除 repo 级条目，且与 `--profile` 互斥；`list`/`profiles`/`upsert-stdin` 拒绝该 flag。chezmoi 92 钩子从 `$HOME` 运行、没有 repo 上下文，可用它显式声明这一点。
- `pi` / `omp` 没有 chezmoi `modify_` 模板，全局由 `agent-env mcp apply` 直接写（chezmoi 92 钩子每次 apply 都会跑）：整体管理顶层 `mcpServers` 键，其余顶层键保留；目标文件不存在且无条目时不创建空文件。
- `list`/`profiles` 只读 `[[servers]]`，忽略 `[[installs]]`。

能力差异：

- `env_vars`（环境变量引用透传）：仅 `codex` / `opencode` 支持；其余（`claude-code` / `trae` / `aiden` / `pi` / `omp`）忽略。
- `startup_timeout_sec`：`codex` 原样写 `startup_timeout_sec`，`opencode` 转成毫秒 `timeout`；其余忽略。
- `bearer_token_env_var`：`codex` / `trae` / `opencode` 保留 env 引用（分别写 `bearer_token_env_var`、`Authorization: Bearer ${VAR}`、`Bearer {env:VAR}`）；`claude-code` / `aiden` / `pi` / `omp` 在 apply 时解析为明文。
- 更新方式：所有 agent 统一为幂等重新 apply（`agent-env mcp apply`），无 watch / 热重载；运行中的 agent 需重启才生效。

### init

```sh
agent-env init PROFILE... [--name N]... [--agent AGENT]... [--apply] [--dry-run]
```

创建或合并 `<git toplevel>/.agent-env.toml`（fallback `$PWD`）：

- 已存在时旧 profiles/agents 在前、CLI 新值去重追加；`mode`/`[vars]`、内联 `[[installs]]` / `[[servers]]` 的内容保留（相对路径与 `${VAR}` 不展开）；原子写（同目录 temp+rename）；注释与排版不保留。
- 至少一个 PROFILE 或 `--name`；非法名与保留字 `global` 均拒绝；`--name`/`--agent` 支持逗号/重复。
- `--dry-run` 打印路径与将写入的完整内容，不落盘。
- `--apply` 写完后再执行 `agent-env skills apply --non-interactive --skip-unchanged`，透传其 exit code。

### 按名安装（add）

npm 风格的单条安装：先**记录**进 `<repo>/.agent-env.toml` 的 `names`，再**安装**（复用对应域的正常 apply）。

```sh
agent-env skills add NAME... [--dry-run]   # NAME 匹配 [[installs]] 的 name 字段
agent-env mcp add NAME...   [--dry-run]    # NAME 匹配 [[servers]] 的 name 字段
```

- **匹配规则：只按 `name` 字段**。skills 只索引带 `name` 的 installs 条目；mcp 索引全部 servers。没有 name 字段的条目暂时不能 add（报错会提示先在全局 config 补 `name = "..."`）。
- **语义 = 记录 + 安装**：name 解析 → 合并进 repo 配置 `names`（文件不存在则创建；已有 profiles/names/agents/mode/vars 原样保留、去重保序、原子写）→ 跑 `skills apply --non-interactive --skip-unchanged` / `mcp apply --non-interactive`。新条目装上、已装的靠 stamp 跳过；重复 add 幂等（names 不新增、stamp skip、不重跑安装）。
- **多 name 一次传入**（支持逗号分隔）：`add a b c`。**先全部解析再变更**——任一未知 name 整体失败（rc=1），报错列出当前可用 name 清单，零副作用。
- **仅 repo 内可用**：非 git repo cwd（或 `--no-repo`）→ rc=1 并提示全局条目用 `apply --no-repo`。
- **global 条目特例**：profiles 含 `global` 的条目本就全局生效——打印 `note: <name> is global; nothing to record`，不写入 names（也不创建空配置），安装仍按条目的 OS 限制执行。
- **`--dry-run`**：打印将写入的 `.agent-env.toml` 完整内容与安装动作预览，零落盘、零安装、零 stamp。
- 安装失败**不回滚记录**（与 apply 语义一致：npx 失败只报 stderr、不写 stamp，下次 apply 重试）。

## `.agent-env.toml`

repo 根目录的声明文件，既可以引用全局清单，也可以直接定义项目专属条目：

```toml
profiles = ["base", "ark-mlops"]   # 可选，kebab-case 字符串数组；不可写 global
names    = ["clickup", "playwright"]  # 可选，按条目 name 点名（跨域匹配）
agents   = ["codex", "opencode"]   # 可选，收窄 repo 级条目的 agents
mode     = "symlink"               # 可选，symlink | copy
[vars]                             # 可选预留表
team = "ark"
```

只读命令与 apply 都接受：`--profile` 覆盖 repo 配置的 profiles（临时，不写回）。缺少文件 = 无选择，不报错；`profiles`/`names` 两者皆无也合法，此时只启用全局条目和当前上下文的内联条目；文件非法（非 kebab、含 `global`、未知 key）→ rc=1。

### 目录专属 skills / MCP（内联定义）

不必为了只在一个项目使用的工具修改 `~/.config/agent-env/config.toml`。直接在该项目的 `.agent-env.toml` 里复用全局清单的 `[[installs]]`（skills）和 `[[servers]]`（MCP）语法：

```toml
# profiles / names 仍可与内联定义混用，也可以完全省略。
agents = ["codex", "opencode"]

[[installs]]
name = "project-skills"       # 可选；命名后可以在子目录同名覆盖
source = "./skills"           # 也支持 "owner/repo"、git URL、~/ 路径
skills = ["*"]
# agents 未填时继承上面的 agents；也可以逐条指定。

[[servers]]
name = "project-api"
type = "streamable-http"
url = "http://127.0.0.1:3000/mcp"

# stdio MCP 示例：
[[servers]]
name = "project-tools"
command = "./bin/project-mcp"
args = ["--stdio"]
env = { API_KEY = "${PROJECT_API_KEY}" }

# 补装该 repo 的 skills 所依赖的 CLI（默认跳过，apply 时加 --allow-hooks 才执行；见下节）
[[installs]]
name = "agent-clis"
source = "./skills"
skills = ["*"]
post_install = [
  { run = "npm install -g @anthropic-ai/claude-code", if_missing = "claude" },
]
```

```sh
agent-env dry-run                     # 预览 skills 安装命令与 MCP 配置
agent-env apply --non-interactive      # 安装到当前项目（内联 post_install 默认跳过）
agent-env apply --non-interactive --allow-hooks   # 审查过配置后，连同内联 post_install 一起执行
agent-env skills resolve              # 包含内联 skills 及其定义文件路径
```

- **自动启用，限定项目级**：内联条目不需要再被 `names` / `profiles` 选中；条目上的非 global `profiles` 仅作分类，不参与选择门禁。`--profile` 不会隐藏它们，`--agent` / `--skill` / MCP `--name` 仍会过滤；`--no-repo` 完全忽略目录配置。
- **沿用目录继承**：当前目录及祖先目录的定义参与合并，不会影响兄弟目录；安装目标仍是 git toplevel（非 git 目录则为 cwd），不是按每条定义所在目录分别安装。在同一个 git repo 的子目录执行，也仍写到该 repo 根目录。
- **同名覆盖**：子层 > 父层 > 全局清单中的同名 repo 级条目，整条替换，不逐字段合并。skills 未填写 `name` 的条目按顺序累加。同一文件中的重复 install name / server name 报错。全局（`profiles = ["global"]`）条目不受覆盖，仍单独同步。
- **agents / mode 默认值**：内联条目的 `agents` 未填或为空时继承合并后的顶层 `agents`；skills 的 `mode` 未填时继承顶层 `mode`。请在顶层或条目上声明目标 agents。已声明 agents 的条目仍受顶层 agents 收窄。
- **与现有命令兼容**：`ls --declared` 会展示内联条目；skills 的 `--force` / `--prune` 将它们视为项目级声明，不会误清理仍在使用的内联 skills。`init` 和按名称 `add` 更新选择器时都会保留内联定义（`add NAME` 本身仍从全局清单查找名称）。
- **路径与密钥**：skills 的 `source`、MCP 的 `command` 若以 `./` / `../` 开头（或是 `.` / `..`），相对于定义它的 `.agent-env.toml` 解析；MCP `args` 保留原样。`${VAR}` 在 MCP `url` / `args` / `env` / `headers` 中沿用 secrets.toml → 环境变量的解析规则。不要把明文 token 提交到仓库。
- **独立使用**：有内联定义时，可以没有全局 config.toml，也可以缺少全局清单中的某一个域；顶层 apply/dry-run 都能运行。若没有全局 `servers` 表，不会改动已有的用户级 MCP 配置；显式的全局 `servers = []` 则仍表示清理全局托管配置。`list` / `profiles` / `mcp upsert-stdin` 仍只读取全局清单。
- **安全边界**：目录配置禁止 `profiles = ["global"]` 与 `scope`；内联 skills 来源和 MCP 命令本身需要信任（npx 会下载并安装 skill 内容，MCP 命令会被 agent 启动）。内联条目的 `post_install` 是唯一在 **apply 时同步执行**任意命令的字段，因此默认跳过，需显式 `--allow-hooks`（见下节）。执行 apply 前应审查仓库及祖先目录的配置，建议先 dry-run。

### 按操作系统安装 skills / MCP

全局 `config.toml` 与目录 `.agent-env.toml` 的 `[[installs]]`、`[[servers]]` 都支持可选的 `os` 字段。按运行 `agent-env` 的操作系统自动筛选，无需为每台机器维护不同清单：

```toml
[[installs]]
name = "macos-skills"
source = "example/macos-skills"
agents = ["codex", "opencode"]
skills = ["*"]
profiles = ["global"]
os = ["darwin"]

[[servers]]
name = "linux-tools"
command = "linux-tools-mcp"
agents = ["codex", "opencode"]
profiles = ["global"]
os = ["linux"]
```

- **名称与默认值**：使用 Go 的 `GOOS` 名称：macOS 是 `darwin`，Linux 是 `linux`，Windows 是 `windows`。`os = ["linux", "darwin"]` 允许多个系统，也接受单字符串 `os = "linux"`。省略字段或 `os = []` 表示所有系统；数组去重、去除名称两侧空格，空名称、未知名称（例如 `macos` / `linxu`）、错误类型会报错。
- **与选择器叠加**：OS 是额外的必要条件。`profiles = ["global"]`、repo 的 `profiles` / `names`、CLI 过滤器都不能越过它；匹配 OS 后仍按现有 profile/name/agent 规则选择。目录内联定义同样受 OS 限制，仍只在项目级生效、不能声明 `global`。
- **同名与层级**：先按现有规则合并，再检查 OS。同一文件中 install name / 内联 server name 仍要求唯一；子层的同名定义即使不匹配当前 OS，也不会回退到父层或全局清单的同名 repo 级定义。需要各 OS 使用不同来源或命令时，声明不同名称的条目并分别设置 `os`；可以给它们相同的 profile。
- **安装与只读视图**：`apply` / `dry-run`、skills 的 `resolve` / `status`、`ls --declared` 和 MCP `upsert-stdin` 一致筛选。被跳过的 skill 不调用安装器、不执行 `post_install`、不写 stamp。`list` 仍展示完整原始清单，`profiles` 仍枚举全部声明的分组，按名称 `add` 仍可记录其他 OS 的条目，实际安装时才筛选。
- **已安装内容**：普通 apply 不自动删除已装 skill；`--prune` 会将当前 OS 不适用且由 agent-env 托管的 skill 视为退役，保留仍适用的声明和手工安装内容。`ls` 仍展示磁盘上已装的内容，不适用的条目在 `--declared` 下标注无活跃声明。全局 MCP 的托管配置会按适用条目重新生成，即使全部被 OS 排除，也会清理旧的托管条目。

### post_install：补装依赖 CLI

`[[installs]]` 条目（全局清单与 `.agent-env.toml` 内联条目语法相同）可声明安装后钩子，用于补装该 skill 依赖的 CLI：

```toml
[[installs]]
source = "krodak/clickup-cli"
name = "clickup"
agents = ["claude-code", "codex", "opencode"]
skills = ["clickup"]
mode = "symlink"
post_install = [
  "npm install -g @krodak/clickup-cli",                                      # 字符串 = 仅 run
  { run = "npm install -g @krodak/clickup-cli", if_missing = "cup" },        # 推荐：缺才装
]
```

- **语义**：`run` 必填（一行 shell 命令，不能含 tab/换行）；`if_missing` 可选，PATH 上能找到该命令就跳过。在该条目的 `npx skills add` 之后立即执行（dry-run 只打印）；同一 source + 同一 hook 集合在一次运行里只执行一次，被 stamp 跳过的条目仍会检查，所以配了 `if_missing` 的 hook 是幂等的。任一 hook 非零退出 → 打印 `post_install failed`，本次 apply 最终以 `N post_install hook(s) failed` 非零退出，其余条目照常继续。hook 不参与 stamp 签名。
- **shell**：hook 以 `-c` 交给 PATH 上第一个可用的 shell：`zsh` → `bash` → `sh`（有 zsh 的机器沿用历史行为；Debian 等无 zsh 的机器走 bash/sh）。dry-run 打印的 `<shell> -c ...` 就是实际使用的 shell。**请把 hook 写成 POSIX sh**：三处都能跑；zsh 专有语法（`${(j:, :)arr}`、`setopt`、`=cmd` 等）落到 bash/sh 会以语法错误失败并计为失败，bash 扩展（`[[ ]]`、数组）在 bash 下能跑、落到 dash 实现的 `sh` 会失败。三者都没有时 hook 不执行：dry-run 打印 `cannot run without a shell`，apply 计为失败并在 stderr 提示。
- **信任边界**：post_install 在 apply 时以你的身份执行任意命令。全局 `~/.config/agent-env/config.toml` 是你自己（chezmoi）维护的文件，其 hook **始终执行**；而 `.agent-env.toml` 来自被 clone 的仓库以及逐级向上的祖先目录——一个被篡改的依赖仓库、或目录树里一个放错位置的祖先配置，都可能借一次普通的 `agent-env apply` 执行任意命令。因此内联条目的 hook：
  - 默认**不执行**。dry-run/apply 都打印 `# post_install: skipped (declared in <path>; pass --allow-hooks to run): <命令>`，结束时 stderr 汇总 `N post_install hook(s) from .agent-env.toml skipped`；apply 退出码仍为 0。
  - 审查过仓库（及祖先目录）的 `.agent-env.toml` 后，用 `agent-env apply --non-interactive --allow-hooks` 显式授权。flag 只对本次运行生效、不写任何状态（不会“信任一次、永久信任”）；`resolve` / `status` / `list` / `profiles` 拒绝它；`--no-repo` 不读目录配置，自然也没有内联 hook。`[[servers]]` 不支持 `post_install`。
  - 取舍：内联 `source` / `command` 本来就要求信任该仓库，但 post_install 是唯一在 apply 时同步执行的字段，危害路径更直接，所以给它单独的显式开关——既保留“clone 后一条命令恢复”（把 `--allow-hooks` 写进恢复命令即可），也不让未经授权的目录配置悄悄执行命令。

## 层级配置（mise 式发现）

`agent-env` 从**当前目录**逐级向上走到 `/`，收集沿途所有 `.agent-env.toml` 并合并（就近优先）。这样可把共享选择放在父目录，子 repo 免重复声明：

```text
~/codes/bytedance/.agent-env.toml                  # profiles = ["ark-mlops"]（团队公共）
~/codes/bytedance/aml/model-proxy/                  # 子 repo 自动继承，无需重复声明
~/codes/bytedance/aml/model-proxy/.agent-env.toml   # 可选：profiles = ["base"]（子层追加）
```

- 发现范围自然包含 `$HOME` 级与 git repo root 级；某层文件存在但解析/校验非法 → 报错退出，消息带该文件完整路径。
- `AGENT_ENV_REPO_CONFIG`（或兼容别名 `AGENT_SKILLS_REPO_CONFIG`）设置时 = **单文件模式**，不向上查找（既有用法完全兼容）。
- 安装目标与 stamp 的 `repo_root` key 仍锚定 **git toplevel**（fallback cwd）——不会把 project 配置写到父目录。

合并规则（多层叠加，就近最深优先）：

| 字段 | 规则 |
|---|---|
| `profiles` | **并集**，就近优先去重保序（父层给公共选择，子层追加特有） |
| `names` | 并集，就近优先去重保序 |
| `agents` | **就近声明胜出**；都没声明 → 空（用条目自身 agents） |
| `mode` | 就近声明胜出 |
| `vars` | 按 key 合并，就近覆盖 |
| `installs` / `servers` | 同名条目就近整条覆盖；未命名的 installs 累加；自动启用且仅项目级 |

有效 profiles（去重排序后）进 stamp 签名：父层配置变化会触发一次重装，属预期。`resolve`/`status` 会先列出发现的配置层（就近在前）与合并后的 profiles/agents；`init` 仍只写/合并 git toplevel（fallback cwd）那一层文件，不跨层合并。

## Profile 与 name 语义

manifest 条目有三态，由 `profiles` 是否包含保留关键字 `global` 决定：

- `profiles = ["global"]` → **全局条目**：不受 repo 选择影响，仍受条目的 `os` 限制。可与其他 tag 混写（如 `["global", "base"]`），global 决定层级，其余 tag 仅分类。
- `profiles = ["bytedance"]`（不含 global）→ **组条目（repo 级）**：按 repo 选择的 profiles 交集门禁。
- **无 `profiles` 字段（或空数组）→ 游离条目**：不属于任何组，任何 profiles 选择都不命中；**只有被 repo 配置 `names` 点名才安装**。

`names` 是 repo 侧的**个体选择器**（`.agent-env.toml` 的 `names = [...]`）：按条目 `name` 跨域匹配——一条 `name = "clickup"` 同时命中同名的 skill 与 MCP server（`[[installs]]` 与 `[[servers]]` 同名允许，这是有意设计）。name 点名可越过 profile 分组；全局条目不受 names 影响。

```toml
# .agent-env.toml
profiles = ["bytedance"]        # 组选择
names    = ["playwright"]       # 个体点名（越过分组）
```

| 场景 | 全局条目 | 组条目 | 游离条目 |
|---|---|---|---|
| 无选择（无 `.agent-env.toml` 无 `--profile`） | 照装 | 跳过并汇总提示 | 跳过并汇总提示 |
| 选择的 profiles 与条目 profiles 有交集 | 照装 | 安装 | — |
| 条目 name ∈ 选择的 names | 照装 | 安装（越过分组） | 安装 |
| 有选择但都不命中 | 照装 | 跳过 | 跳过 |
| repo 配置声明 agents | 不受影响 | agents ∩ repo agents（含 name 选中的条目），空则跳过 | 同左 |

> 两域门禁统一（skills 与 MCP 行为一致）。`global` 仍不可出现在 profiles/names 中。MCP `--name` CLI 过滤器是在“已活跃集合”内的二次收窄，与 repo 配置的 `names` 选择器是两层语义。

## 统一配置、secrets 与脱敏

`config.toml` 一个文件两个顶层表：`[[installs]]`（skills）与 `[[servers]]`（MCP）；两个域各取所需、互相忽略。`.agent-env.toml` 的内联定义复用这些字段，但禁止 `global` 与 `scope`（`post_install` 需 `--allow-hooks` 才执行），并校验两个域的定义。关键字段：

- `[[installs]]`：`source`(必填)、`name`(可选，kebab-case，跨 installs 唯一；供 repo `names` 点名)、`agents`、`skills`（`["*"]`=全部）、`profiles`(可选；缺省/空 = 游离)、`os`(可选；缺省/空 = 所有系统)、`mode`、`post_install`、`installer`（仅 `skills`）、`env`。
- `[[servers]]`：`name`(必填)、`type`（`stdio`/`streamable-http`，另兼容 `sse`）、`command`、`args`、`url`、`env`、`headers`、`env_vars`、`bearer_token_env_var`、`profiles`(可选；缺省/空 = 游离)、`os`(可选；缺省/空 = 所有系统)、`startup_timeout_sec`。

**agents**：本仓库统一使用 `["claude-code", "codex", "opencode"]`（`[[installs]]` 与 `[[servers]]` 都是）。MCP 域的 canonical 名是 `claude-code`；历史写法 `claude` 仍作为别名被接受，并在解析期归一化为 `claude-code`（`--agent claude` 与 `--agent claude-code` 等价）。trae / aiden / pi 的 writer 代码仍保留并受支持，但当前配置不再使用（休眠状态）；需要时把对应名字加进条目 `agents` 即可。

`${VAR}` 在解析期统一展开，覆盖范围：`[[servers]]` 的 `args` 元素、`url`、`env` 值、`headers` 值。解析顺序：`~/.config/agent-env/secrets.toml` 的 exact key → lowercase key → 环境变量 → 空串（静默）。

dry-run 脱敏：**来自 secrets.toml 的所有值出现即替换为 `***redacted***`**（无论出现在 CLI 命令还是渲染的 config block）；env 兜底值不脱敏。apply 写入目标文件的是真实值。

## chezmoi 集成点

| 位置 | 作用 |
|---|---|
| `dot_config/agent-env/config.toml` | 全局配置源（真实文件，非模板）→ `~/.config/agent-env/config.toml` |
| `dot_config/agent-env/private_secrets.toml` | 全部 token（chezmoi private，不进 repo） |
| `~/.local/bin/agent-env` | 由 `install.zsh` 安装并拥有；91/92 钩子按 PATH → `~/.local/bin/agent-env` 查找 |
| `.chezmoiscripts/run_onchange_after_91_agent-env-skills.sh.tmpl` | 全局 skills 自动同步（fingerprint = `dot_config/agent-env/config.toml` sha256；容错不阻塞） |
| `.chezmoiscripts/run_after_92_agent-env-mcp.sh.tmpl` | claude/aiden + 配置顺序收敛（每次 apply 运行） |
| `dot_codex/modify_private_config.toml.tmpl` | codex 全局 modify_（base + `agent-env mcp upsert-stdin --agent codex`） |
| `dot_trae/modify_traecli.yaml.tmpl` | trae 全局 modify_ |
| `dot_config/opencode/modify_opencode.jsonc.tmpl` | opencode 全局 modify_ |
| `dot_config/1mcp/mcp.json.tmpl`、`dot_pi/agent/mcp.json.tmpl` | 读全局配置的 `[[servers]]`，仅渲染 profiles 含 `global` 的条目并解析 `${VAR}` |
| `dot_config/zsh/config.d/common/{skills,mcp}.zsh` | 便捷函数 `agent-skills` / `agent-mcp`（包装 `agent-env skills\|mcp`） |

## 从 tag 发版

推送形如 `v1.2.3` 的 tag 会触发 `.github/workflows/release.yml`：

1. `test` job：`gofmt` 检查 + `go vet ./...` + `go test ./...`（与 `.github/workflows/ci.yml` 相同）。
2. `build` job（matrix）：交叉编译 `darwin/amd64`、`darwin/arm64`、`linux/amd64`、`linux/arm64`，版本号由 tag 经 `-ldflags -X .../internal/version.Version=${GITHUB_REF_NAME}` 注入；每个平台打 `agent-env_<os>_<arch>.tar.gz`（内含二进制 + `README.md`），并生成 `.sha256`。
3. `release` job：汇总产物，用 `softprops/action-gh-release@v2` 创建 Release。

这些 Release 产物正是 `install.zsh` 消费的对象，因此发版后安装脚本无需改动即可安装新版本。

`.github/workflows/ci.yml` 在每次 push（所有分支）与 pull_request 上跑同样的检查。

## 环境变量

| 变量 | 作用 |
|---|---|
| `AGENT_ENV_CONFIG` | 覆盖全局配置路径（canonical；默认 `~/.config/agent-env/config.toml`） |
| `AGENT_SKILLS_MANIFEST` | 兼容覆盖同一份合并配置路径 |
| `AGENT_SKILLS_STATE` | 覆盖 skills stamp 文件路径（默认 `$HOME/.local/state/` 下的 `state.tsv`） |
| `AGENT_ENV_CACHE_DIR` | 覆盖共享来源仓库路径（默认 `~/.cache/agent-env`，遵循 `XDG_CACHE_HOME`） |
| `AGENT_MCP_SECRETS` | 覆盖 secrets 路径（默认 `~/.config/agent-env/secrets.toml`） |
| `AGENT_ENV_REPO_CONFIG` | 覆盖 repo 配置路径（旧名 `AGENT_SKILLS_REPO_CONFIG` 静默兼容） |
| `CLAUDE_JSON` | 覆盖 `~/.claude.json`（全局 claude MCP patch 目标） |
| `AGENT_SKILLS_SYNC_BIN` | 覆盖 `agent-env init --apply` 调用的可执行文件（默认 re-exec 自身） |
| `AGENT_ENV_NO_UPDATE_CHECK` | `1`/`true` 关闭启动升级检查 |
| `AGENT_ENV_RELEASE_BASE` | 覆盖 release base URL（默认 `https://github.com/yanickxia/agent-env`；internal/testing 用） |

## 测试

```sh
go test ./...
```

table-driven Go 测试覆盖：manifest/repo config 校验矩阵（含 global 保留字、scope 字段拒绝）、全局条目无选择照装、repo 级无选择两域都跳过、profile 选择/交集/agents 收窄、stamp 签名与真实状态文件字节兼容、installer 命令构造、claude symlink 特例、skip-unchanged 全流程、`--prune` 矩阵（全局/repo 剪枝、手工安装保护、同名保护、dry-run 只列表、lock 缺失、force 组合、只读拒绝）、MCP `${VAR}`/脱敏、三渲染器 marker 语义、claude 保序 patch、upsert-stdin 与 apply 字节等价、aiden 命令构造、init 新建/合并/apply 透传、post_install 的 shell 选择（zsh→bash→sh、无 shell、if_missing 守卫）与内联 hook 的 `--allow-hooks` 门禁、顶层 all-in-one 双域执行/失败聚合/flag 透传、`ls` 门禁矩阵（profile/name/agents 与 apply 一致、三格式 MCP 解析、wildcard lock 反查、stale/not-installed 注解、provider 过滤与别名）。

## 文件布局

```text
cmd/agent-env/main.go          # 入口
internal/cli/                  # cobra 命令树（含顶层 apply/dry-run）
internal/config/               # 统一配置 + secrets + repo config 解析
internal/skills/               # skills 域
internal/mcp/                  # MCP 域（渲染器 / claude patch / upsert-stdin）
internal/inventory/            # ls 域：磁盘扫描 + 声明匹配（只读盘点）
internal/repoinit/             # agent-env init
internal/stamp/                # stamp 读写 + 签名
internal/sourcecache/          # 按来源共享 skills + 更新/迁移/清理
internal/version/              # 版本变量（ldflags 注入）
config.example.toml            # 全局配置样例（真实部署由 chezmoi 管理）
install.zsh                    # 安装器
.github/workflows/{ci,release}.yml
go.mod / go.sum
bin/agent-env                  # 构建产物（gitignored）
```

## 设计文档

完整设计与决策记录：`~/.local/share/chezmoi/docs/agent-skills-profile-manager.md`。
