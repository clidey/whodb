#!/bin/bash
#
# Copyright 2026 Clidey, Inc.
#
# Licensed under the Apache License, Version 2.0 (the "License");
# you may not use this file except in compliance with the License.
# You may obtain a copy of the License at
#
#     http://www.apache.org/licenses/LICENSE-2.0
#
# Unless required by applicable law or agreed to in writing, software
# distributed under the License is distributed on an "AS IS" BASIS,
# WITHOUT WARRANTIES OR CONDITIONS OF ANY KIND, either express or implied.
# See the License for the specific language governing permissions and
# limitations under the License.
#

# Uploads one snap and releases it to a channel.
#
# The Snap Store keeps every uploaded file and refuses the same file a second
# time. When a release job is re-run after one of its uploads already went
# through, that refusal is not a failure: the revision is in the store, and
# only its release to the channel is still to be checked.
#
# Usage: snap-publish.sh <snap-file> <arch> <version> <channel>

set -euo pipefail

SNAP_FILE="$1"
ARCH="$2"
VERSION="$3"
CHANNEL="$4"
SNAP_NAME="whodb"
SNAPCRAFT="${SNAPCRAFT:-/snap/bin/snapcraft}"

LOG=$(mktemp)
trap 'rm -f "$LOG"' EXIT

if "$SNAPCRAFT" upload "$SNAP_FILE" --release "$CHANNEL" 2>&1 | tee "$LOG"; then
  exit 0
fi

# The store reports a repeated file against its hash field.
if ! grep -q 'binary_sha3_384' "$LOG"; then
  exit 1
fi

# Columns: Rev. Uploaded Arches Version Channels (newest first).
REVISION_LINE=$("$SNAPCRAFT" revisions "$SNAP_NAME" --arch "$ARCH" | awk -v v="$VERSION" '$4 == v { print; exit }')
if [ -z "$REVISION_LINE" ]; then
  echo "::error::The store refused $SNAP_FILE as already uploaded, but lists no $ARCH revision at version $VERSION"
  exit 1
fi

REVISION=$(echo "$REVISION_LINE" | awk '{ print $1 }')
CHANNELS=$(echo "$REVISION_LINE" | awk '{ print $5 }')

# A trailing * marks the revision a channel currently serves.
case ",$CHANNELS," in
  *",latest/$CHANNEL*,"*)
    echo "✅ $SNAP_FILE is already revision $REVISION, released to $CHANNEL"
    ;;
  *)
    echo "$SNAP_FILE is already revision $REVISION; releasing it to $CHANNEL"
    "$SNAPCRAFT" release "$SNAP_NAME" "$REVISION" "$CHANNEL"
    ;;
esac
