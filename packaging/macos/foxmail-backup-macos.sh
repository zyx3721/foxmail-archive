#!/usr/bin/env bash
# ---------------------------------------------------------------------------
# Foxmail for Mac 整目录备份 / 恢复
#
# 备份的是 Foxmail 的本地数据目录（默认
#   ~/Library/Containers/com.tencent.Foxmail/Data/Library/Foxmail
# ），里面有 Preferences（账号列表与设置）和 Profiles（每个账号一个目录，
# 账号目录里是 messages.db + Mail/ + config/key_value.db）。整目录拷走 =
# 所有账号、所有文件夹、所有邮件、已读标记、标签、草稿状态全部保留。
#
# 用法：
#   bash foxmail-backup-macos.sh                      # 备份到 ~/Desktop/Foxmail备份_<时间>
#   bash foxmail-backup-macos.sh /Volumes/U盘/fox    # 备份到指定目录
#   bash foxmail-backup-macos.sh restore <备份目录>    # 从备份恢复（会先把现有数据改名留底）
#   bash foxmail-backup-macos.sh list <备份目录>       # 只列备份里的账号和封数
#
# 备份前必须完全退出 Foxmail（Cmd+Q）：运行中的 Foxmail 会锁 messages.db，
# 边跑边拷可能拷到半个事务，恢复后库会坏。
# ---------------------------------------------------------------------------
set -u

FOXMAIL_DIR="${FOXMAIL_DATA_DIR:-$HOME/Library/Containers/com.tencent.Foxmail/Data/Library/Foxmail}"
STAMP="$(date +%Y%m%d_%H%M%S)"

die() { printf '错误：%s\n' "$1" >&2; exit 1; }
info() { printf '%s\n' "$1"; }

usage() {
  cat <<'TXT'
Foxmail for Mac 整目录备份 / 恢复

备份的是 Foxmail 的本地数据目录（默认
  ~/Library/Containers/com.tencent.Foxmail/Data/Library/Foxmail），
里面有 Preferences（账号列表与设置）和 Profiles（每个账号一个目录：messages.db +
Mail/ + config/key_value.db）。整目录拷走 = 所有账号、所有文件夹、所有邮件、
已读标记、标签、草稿状态全部保留。

用法：
  bash foxmail-backup-macos.sh                      备份到 ~/Desktop/Foxmail备份_<时间>
  bash foxmail-backup-macos.sh /Volumes/U盘/fox    备份到指定目录
  bash foxmail-backup-macos.sh list <备份目录>       只看备份里有哪些账号、各多少封
  bash foxmail-backup-macos.sh restore <备份目录>    从备份恢复（现有数据先改名留底）

备份前必须完全退出 Foxmail（Cmd+Q），pgrep -x Foxmail 应无输出：运行中的
Foxmail 会锁 messages.db，边跑边拷可能拷到半个事务，恢复后库会坏。
TXT
  exit 0
}

foxmail_running() {
  pgrep -x Foxmail >/dev/null 2>&1
}

# 账号目录 = Profiles 下含 messages.db 的一级子目录
account_dirs() {
  local base="$1"
  [ -d "$base" ] || return 0
  local d
  for d in "$base"/*; do
    [ -d "$d" ] || continue
    [ -f "$d/messages.db" ] && printf '%s\n' "$d"
  done
}

account_mail_count() {
  [ -d "$1/Mail" ] || { echo 0; return; }
  find "$1/Mail" -type f -name '*.mail' 2>/dev/null | wc -l | tr -d ' '
}

account_folder_count() {
  local db="$1/messages.db"
  [ -f "$db" ] || { echo 0; return; }
  if command -v sqlite3 >/dev/null 2>&1; then
    sqlite3 "$db" "select count(*) from boxes" 2>/dev/null || echo '?'
  else
    echo '?'
  fi
}

check_process() {
  if foxmail_running && [ "${FOXMAIL_BACKUP_ALLOW_RUNNING:-0}" != "1" ]; then
    die "Foxmail 正在运行，先完全退出（Cmd+Q，或菜单里退出），确认 pgrep -x Foxmail 无输出后再跑一次。"
  fi
}

do_backup() {
  local dest="${1:-$HOME/Desktop/Foxmail备份_$STAMP}"
  check_process
  [ -d "$FOXMAIL_DIR" ] || die "找不到 Foxmail 数据目录：${FOXMAIL_DIR}（装过并打开过 Foxmail 才会有）"

  if [ -e "$dest" ] && [ -n "$(ls -A "$dest" 2>/dev/null)" ]; then
    die "目标目录已存在且不为空：${dest}（换一个目录，别覆盖已有备份）"
  fi
  mkdir -p "$dest" || die "建不了目标目录：$dest"

  info "备份源：$FOXMAIL_DIR"
  info "备份到：$dest"
  info "开始复制（大小决定耗时，几百 MB 一般一两分钟）…"

  # ditto 比 cp -R 更保真：权限、扩展属性、ACL 都保留，恢复后 Foxmail 能直接用
  ditto "$FOXMAIL_DIR" "$dest/$(basename "$FOXMAIL_DIR")" || die "复制失败"

  # Log 只是运行日志，占地方又没用，删掉
  rm -rf "$dest/$(basename "$FOXMAIL_DIR")/Log"

  local src_size total_mails total_accounts
  total_accounts=0
  total_mails=0
  local lines=""
  local acc
  while IFS= read -r acc; do
    [ -n "$acc" ] || continue
    total_accounts=$((total_accounts + 1))
    local n f
    n=$(account_mail_count "$acc")
    f=$(account_folder_count "$acc")
    total_mails=$((total_mails + n))
    lines="$lines  · $(basename "$acc")：${n} 封 / ${f} 个文件夹
"
  done <<EOF
$(account_dirs "$dest/$(basename "$FOXMAIL_DIR")/Profiles")
EOF

  src_size=$(du -sh "$dest" 2>/dev/null | awk '{print $1}')

  {
    echo "Foxmail for Mac 数据备份"
    echo "========================"
    echo ""
    echo "备份时间：$(date '+%Y-%m-%d %H:%M:%S')"
    echo "来源目录：$FOXMAIL_DIR"
    echo "备份大小：$src_size"
    echo "账号数量：$total_accounts"
    echo "邮件总数：$total_mails"
    echo ""
    echo "账号清单："
    printf '%s' "$lines"
    echo ""
    echo "怎么恢复："
    echo "1. 完全退出 Foxmail（Cmd+Q），pgrep -x Foxmail 应无输出。"
    echo "2. 把备份目录里的 $(basename "$FOXMAIL_DIR") 文件夹，整体放回："
    echo "   ~/Library/Containers/com.tencent.Foxmail/Data/Library/"
    echo "   覆盖前先把现有的 Foxmail 文件夹改名留底（如 Foxmail.old）。"
    echo "3. 重新打开 Foxmail，账号、文件夹、邮件、已读状态都在。"
    echo ""
    echo "也可以直接用本脚本恢复："
    echo "   bash foxmail-backup-macos.sh restore \"$(cd "$dest" && pwd)\""
  } > "$dest/备份说明.txt"

  info ""
  info "完成：${dest}（${src_size}）"
  info "账号 $total_accounts 个 / 邮件 $total_mails 封"
  printf '%s' "$lines"
  info ""
  info "备份说明已写入：$dest/备份说明.txt"
  info "提醒：备份里含完整邮件内容，放到 U 盘/网盘前注意别外泄。"
}

do_list() {
  local dir="$1"
  local base="$dir/$(basename "$FOXMAIL_DIR")"
  [ -d "$base" ] || base="$dir"
  [ -d "$base/Profiles" ] || die "这不像 Foxmail 备份目录：$dir"
  info "备份目录：$base"
  local total=0 acc
  while IFS= read -r acc; do
    [ -n "$acc" ] || continue
    local n f
    n=$(account_mail_count "$acc")
    f=$(account_folder_count "$acc")
    total=$((total + n))
    printf '  · %s：%s 封 / %s 个文件夹\n' "$(basename "$acc")" "$n" "$f"
  done <<EOF
$(account_dirs "$base/Profiles")
EOF
  info "合计 $total 封，占用 $(du -sh "$base" | awk '{print $1}')"
}

do_restore() {
  local dir="$1"
  check_process
  local base="$dir/$(basename "$FOXMAIL_DIR")"
  [ -d "$base/Profiles" ] || base="$dir"
  [ -d "$base/Profiles" ] || die "这不像 Foxmail 备份目录：$dir"

  info "将用备份覆盖：$FOXMAIL_DIR"
  info "备份来源：$base"
  info "现有的 Foxmail 数据会先改名留底（加 .old_${STAMP}），确认无误后再自己删。"
  printf '继续？输入 yes 回车：'
  local ans=""
  read -r ans || true
  [ "$ans" = "yes" ] || { info "已取消"; exit 0; }

  if [ -d "$FOXMAIL_DIR" ]; then
    mv "$FOXMAIL_DIR" "$FOXMAIL_DIR.old_$STAMP" || die "备份现有数据失败（可能有权限或进程占用）"
    info "原数据已改名：$FOXMAIL_DIR.old_$STAMP"
  fi
  mkdir -p "$(dirname "$FOXMAIL_DIR")"
  ditto "$base" "$FOXMAIL_DIR" || die "恢复失败，原数据仍在 $FOXMAIL_DIR.old_$STAMP"
  info "恢复完成：$FOXMAIL_DIR"
  info "打开 Foxmail 检查账号和文件夹，确认正常后再删 .old_$STAMP 目录。"
}

cmd="${1:-backup}"
case "$cmd" in
  -h|--help|help) usage ;;
  backup)  shift || true; do_backup "${1:-}" ;;
  list)    [ $# -ge 2 ] || die "用法：bash $0 list <备份目录>"; do_list "$2" ;;
  restore) [ $# -ge 2 ] || die "用法：bash $0 restore <备份目录>"; do_restore "$2" ;;
  *)       # 第一个参数不是命令，就当成「备份到哪个目录」
           do_backup "$cmd" ;;
esac
