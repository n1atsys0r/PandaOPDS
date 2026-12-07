#!/bin/sh
# 把存量归档母本 <gid>.zip 统一改名为 gid@token.zip。
#
# 文件名是文档身份，所以每个文件都要「改文件 + 改 archive_versions.archive_path
# + 改 documents.archive_path」成对完成；只 mv 会让下一次扫描把新名字登记成新文档。
#
# 默认只预览，--apply 才真正执行。执行前请停止 PandaOPDS 服务并备份数据库与归档目录。
set -eu

usage() {
	cat <<'USAGE'
用法: rename-archive-payloads.sh [选项]

  --db PATH     SQLite 数据库文件（默认取 $DATABASE_PATH）
  --dir PATH    归档目录 ARCHIVE_DIR（默认取 $ARCHIVE_DIR）
  --apply       实际执行改名与数据库更新；不加时只预览
  --dry-run     仅预览（默认行为，便于显式书写）
  --limit N     本次最多处理 N 个文件
  -h, --help    显示本帮助

示例:
  docker compose stop pandaopds
  DATABASE_PATH=/config/pandaopds.db ARCHIVE_DIR=/data/archives \
    sh scripts/rename-archive-payloads.sh
  DATABASE_PATH=/config/pandaopds.db ARCHIVE_DIR=/data/archives \
    sh scripts/rename-archive-payloads.sh --apply

脚本只处理路径形如 <gid>.zip 或 <gid>/<gid>.zip 的母本；archive.zip 这类旧版布局
不改名。已改名、目标已存在、存在未完成删除意图或指纹不符的条目会被跳过并列出。
USAGE
}

DB=${DATABASE_PATH:-}
DIR=${ARCHIVE_DIR:-}
APPLY=0
LIMIT=0

while [ $# -gt 0 ]; do
	case $1 in
	--db)
		[ $# -ge 2 ] || { echo "--db 需要参数" >&2; exit 2; }
		DB=$2
		shift 2
		;;
	--dir)
		[ $# -ge 2 ] || { echo "--dir 需要参数" >&2; exit 2; }
		DIR=$2
		shift 2
		;;
	--apply)
		APPLY=1
		shift
		;;
	--dry-run)
		APPLY=0
		shift
		;;
	--limit)
		[ $# -ge 2 ] || { echo "--limit 需要参数" >&2; exit 2; }
		LIMIT=$2
		shift 2
		;;
	-h | --help)
		usage
		exit 0
		;;
	*)
		echo "未知参数: $1" >&2
		usage >&2
		exit 2
		;;
	esac
done

[ -n "$DB" ] || { echo "缺少数据库路径：用 --db 或 \$DATABASE_PATH 指定" >&2; exit 2; }
[ -n "$DIR" ] || { echo "缺少归档目录：用 --dir 或 \$ARCHIVE_DIR 指定" >&2; exit 2; }
command -v sqlite3 >/dev/null 2>&1 || { echo "需要 sqlite3 命令行工具" >&2; exit 2; }
[ -f "$DB" ] || { echo "数据库不存在: $DB" >&2; exit 2; }
[ -d "$DIR" ] || { echo "归档目录不存在: $DIR" >&2; exit 2; }

case $LIMIT in
'' | *[!0-9]*)
	echo "--limit 需要非负整数" >&2
	exit 2
	;;
esac

DB=$(cd "$(dirname "$DB")" && pwd)/$(basename "$DB")
DIR=$(cd "$DIR" && pwd)

mode=预览
[ "$APPLY" -eq 1 ] && mode=执行
echo "rename-archive-payloads: db=$DB dir=$DIR mode=$mode"
if [ "$APPLY" -eq 1 ]; then
	echo "注意: 请确认 PandaOPDS 服务已停止，且已备份数据库与归档目录。"
fi

file_size() {
	if stat -c %s "$1" >/dev/null 2>&1; then
		stat -c %s "$1"
	else
		stat -f %z "$1"
	fi
}

file_mtime_ns() {
	if stat -c %.9Y "$1" >/dev/null 2>&1; then
		stat -c %.9Y "$1" | tr -d '\n.' | cut -c1-19
	elif command -v python3 >/dev/null 2>&1; then
		python3 -c 'import os,sys; print(os.stat(sys.argv[1]).st_mtime_ns)' "$1"
	else
		printf ''
	fi
}

q() {
	sqlite3 -noheader -separator '	' "$DB" "$1"
}

# 只选出「路径就是 <gid>.zip」或「路径末段是 <gid>.zip」的母本。
candidates() {
	q "SELECT p.gid, lower(p.token), v.archive_path
	     FROM archive_versions v
	     JOIN publications p ON p.id = v.publication_id
	    WHERE p.provider = 'eh'
	      AND v.archive_path <> ''
	      AND (v.archive_path = p.gid || '.zip'
	           OR v.archive_path LIKE '%/' || p.gid || '.zip')
	    ORDER BY p.gid, p.token;"
}

renamed=0
resumed=0
skipped=0
failed=0

skip() {
	skipped=$((skipped + 1))
	echo "  [跳过] $1: $2"
}

fail() {
	failed=$((failed + 1))
	echo "  [失败] $1: $2" >&2
}

while IFS='	' read -r gid token old extra; do
	[ -n "${gid:-}" ] || continue
	if [ -n "${extra:-}" ]; then
		skip "$gid" "路径含制表符，无法安全处理"
		continue
	fi
	case $gid in *[!0-9]*) skip "$gid" "gid 不是数字"; continue ;; esac
	case $token in '' | *[!0-9a-f]*) skip "$gid/$token" "token 不是 10 位小写十六进制，改名后不会被识别"; continue ;; esac
	[ ${#token} -eq 10 ] || { skip "$gid/$token" "token 不是 10 位小写十六进制，改名后不会被识别"; continue; }
	case $old in *\'*) skip "$old" "路径含单引号，请手工处理"; continue ;; esac

	case $old in
	*/*) new="${old%/*}/$gid@$token.zip" ;;
	*) new="$gid@$token.zip" ;;
	esac
	[ "$old" != "$new" ] || continue

	if [ "$LIMIT" -gt 0 ] && [ $((renamed + resumed)) -ge "$LIMIT" ]; then
		echo "已达到 --limit ${LIMIT}，停止"
		break
	fi

	src="$DIR/$old"
	dst="$DIR/$new"
	move=1
	if [ -f "$src" ]; then
		if [ -e "$dst" ]; then
			skip "$old" "目标已存在: $new"
			continue
		fi
	elif [ -f "$dst" ]; then
		# 上次在 mv 之后、写库之前中断；只补数据库。
		move=0
	else
		skip "$old" "文件不存在"
		continue
	fi

	busy=$(q "SELECT (SELECT COUNT(*) FROM archive_delete_intents
	                   WHERE provider='eh' AND root_gid=$gid AND lower(root_token)='$token'
	                     AND status IN ('pending','needs_review'))
	                + (SELECT COUNT(*) FROM archive_works
	                   WHERE provider='eh' AND gid=$gid AND lower(token)='$token'
	                     AND json_extract(raw_state_json,'\$.cleanup_previous_zip') IS NOT NULL);")
	if [ "${busy:-0}" != "0" ]; then
		skip "$old" "存在未完成的删除意图或升级清理，先在服务内完成"
		continue
	fi

	doc_new=$(q "SELECT COUNT(*) FROM documents WHERE archive_path='$new' AND status='available';")
	if [ "${doc_new:-0}" != "0" ]; then
		skip "$old" "已有文档登记在新路径 $new"
		continue
	fi

	if [ "$move" -eq 1 ]; then
		fingerprints=$(q "SELECT size, mtime_ns FROM documents
		                    WHERE archive_path='$old' AND status IN ('available','invalid');")
		if [ -n "$fingerprints" ]; then
			size=$(file_size "$src")
			mtime=$(file_mtime_ns "$src")
			if printf '%s\n' "$fingerprints" | cut -f1 | grep -vxF "$size" | grep -q .; then
				skip "$old" "文件大小与文档记录不符"
				continue
			fi
			if [ -n "$mtime" ] && printf '%s\n' "$fingerprints" | cut -f2 | grep -vxF "$mtime" | grep -q .; then
				skip "$old" "文件修改时间与文档记录不符"
				continue
			fi
		fi
	fi

	if [ "$APPLY" -eq 0 ]; then
		renamed=$((renamed + 1))
		echo "  [计划] $old -> $new"
		continue
	fi

	if [ "$move" -eq 1 ]; then
		if ! mv "$src" "$dst"; then
			fail "$old" "改名失败"
			continue
		fi
	fi

	if ! sqlite3 "$DB" "PRAGMA busy_timeout=5000;
BEGIN IMMEDIATE;
UPDATE archive_versions SET archive_path='$new' WHERE archive_path='$old';
UPDATE documents SET archive_path='$new', updated_at=strftime('%Y-%m-%dT%H:%M:%fZ','now')
 WHERE archive_path='$old' AND status IN ('available','invalid');
COMMIT;" >/dev/null; then
		[ "$move" -eq 1 ] && mv "$dst" "$src" 2>/dev/null || true
		fail "$old" "数据库更新失败，已回滚改名"
		continue
	fi

	left=$(q "SELECT (SELECT COUNT(*) FROM archive_versions WHERE archive_path='$old')
	               + (SELECT COUNT(*) FROM documents
	                  WHERE archive_path='$old' AND status IN ('available','invalid'));")
	if [ "${left:-0}" != "0" ]; then
		if [ "$move" -eq 1 ]; then
			mv "$dst" "$src" 2>/dev/null || true
		fi
		fail "$old" "更新后仍残留旧路径引用，已回滚改名"
		continue
	fi

	if [ "$move" -eq 1 ]; then
		renamed=$((renamed + 1))
		echo "  [改名] $old -> $new"
	else
		resumed=$((resumed + 1))
		echo "  [补全] $old -> ${new}（文件已在新位置，只更新数据库）"
	fi
done <<EOF
$(candidates)
EOF

echo "汇总: 改名=$renamed 补全=$resumed 跳过=$skipped 失败=$failed"
if [ "$APPLY" -eq 0 ]; then
	echo "预览模式，未改动任何文件或记录；确认无误后加 --apply 执行。"
fi
[ "$failed" -eq 0 ] || exit 1
