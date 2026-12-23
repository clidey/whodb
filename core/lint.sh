#!/usr/bin/env bash
# Wrapper for golangci-lint with gounslop module plugin (pinned to latest commit).
# The custom binary (golangci-lint + gounslop) is built once into $TMPDIR
# and reused. Its name carries a hash of .custom-gcl.yml, so a binary built
# from another version of that file (another branch, or an edit) is never run
# for this one. Pass all arguments through, e.g.:
#   ./lint.sh run ./...
#   ./lint.sh fmt ./...
#   ./lint.sh --binary-path   (prints the binary's path; builds nothing)
set -euo pipefail

SCRIPT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"

# SHA-256 of the build config, from whichever tool the machine has.
config_hash() {
	local config="${SCRIPT_DIR}/.custom-gcl.yml"
	if command -v sha256sum >/dev/null 2>&1; then
		sha256sum "${config}" | cut -d' ' -f1
	elif command -v shasum >/dev/null 2>&1; then
		shasum -a 256 "${config}" | cut -d' ' -f1
	else
		echo "lint.sh: ERROR: neither sha256sum nor shasum is installed" >&2
		exit 1
	fi
}
hash="$(config_hash)"
NAME="whodb-custom-gcl-${hash:0:16}"
BINARY="${TMPDIR:-/tmp}/${NAME}"

# safe <file>: owned by this user and writable by no one else, so no other
# user of a shared temp directory (/tmp when TMPDIR is unset) planted it.
safe() {
	[ -O "$1" ] && [ -z "$(find "$1" -prune \( -perm -020 -o -perm -002 \))" ]
}

if [ "${1-}" = "--binary-path" ]; then
	echo "${BINARY}"
	exit 0
fi

if [ -e "${BINARY}" ] && ! safe "${BINARY}"; then
	echo "lint.sh: ERROR: ${BINARY} is not owned by you or is writable by others; delete it and rerun" >&2
	exit 1
fi

# Build if missing
if [ ! -x "${BINARY}" ]; then
	echo "lint.sh: custom binary not found, building..." >&2
	cd "${SCRIPT_DIR}"
	golangci-lint custom --destination "${TMPDIR:-/tmp}" --name "${NAME}"
	if [ ! -x "${BINARY}" ]; then
		echo "lint.sh: ERROR: build did not produce ${BINARY}" >&2
		exit 1
	fi
	echo "lint.sh: custom binary built at ${BINARY}" >&2
fi

# Default to ./... if no paths provided
if [ $# -eq 0 ]; then
	exec "${BINARY}" run --allow-serial-runners --config "${SCRIPT_DIR}/.golangci.yml" ./...
elif [ "$1" = "run" ]; then
	shift
	exec "${BINARY}" run --allow-serial-runners --config "${SCRIPT_DIR}/.golangci.yml" "$@"
else
	exec "${BINARY}" "$@"
fi
