
# shellcheck shell=sh disable=SC2154 # repo, tools, default_dir, and files come first.

# fetch downloads one file: $1 how, $2 URL, $3 size, $4 hash, $5 path.
# It is a string because xargs runs it in a shell of its own.
# shellcheck disable=SC2016
fetch='
set -u
[ $# -eq 5 ] || exit 0
out=$dest/$5
tmp=$out.shpiel-part

# Weights are named by sha256. A 40-digit hash is a git object id, which
# Hugging Face uses for small files.
matches() {
	[ "$(wc -c <"$1")" -eq "$2" ] || return 1
	if [ "${#3}" -eq 40 ]; then
		sum=$({ printf "blob %s\0" "$2"; cat "$1"; } | sha1sum)
	else
		sum=${4:-$(sha256sum <"$1")}
	fi
	[ "${sum%% *}" = "$3" ]
}

download() {
	case $1 in
	shpiel)
		# Shpiel may have to fetch the file first, so allow it to be silent.
		# The token goes in on stdin to stay out of the process list.
		if [ -n "${HF_TOKEN:-}" ]; then
			printf "header = \"Authorization: Bearer %s\"\n" "$HF_TOKEN" |
				curl -fsS --connect-timeout 10 --retry 3 -K - "$2"
		else
			curl -fsS --connect-timeout 10 --retry 3 "$2"
		fi
		;;
	*)
		curl -fsS --connect-timeout 10 --retry 3 --speed-limit 1000 --speed-time 60 "$2"
		;;
	esac
}

mkdir -p "$(dirname "$out")" || exit 1
if [ -f "$out" ] && matches "$out" "$3" "$4"; then
	echo "have $5"
	exit 0
fi
for try in 1 2 3; do
	if [ "$1" = zstd ]; then
		sum=$(download "$1" "$2" | zstd -dcq | tee "$tmp" | sha256sum)
	else
		sum=$(download "$1" "$2" | tee "$tmp" | sha256sum)
	fi
	if matches "$tmp" "$3" "$4" "$sum"; then
		mv "$tmp" "$out" || exit 1
		echo "done $5"
		exit 0
	fi
done
echo "shpiel: could not download $5" >&2
exit 1
'

# Everything runs from here, so a script cut off in transit does nothing.
main() {
	dest=${1:-$default_dir}
	export dest
	for tool in $tools; do
		if ! command -v "$tool" >/dev/null 2>&1; then
			echo "shpiel: $tool is required but not installed" >&2
			exit 1
		fi
	done
	if ! files | tr '\n' '\0' | xargs -0 -n 5 -P "${SHPIEL_JOBS:-64}" sh -c "$fetch" sh; then
		echo "shpiel: $repo is incomplete; run this again to fetch what is missing" >&2
		exit 1
	fi
	echo "shpiel: $repo is in $dest"
}

main "$@"
