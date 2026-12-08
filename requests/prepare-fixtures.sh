set -euo pipefail
CV_HTTP_REQUEST_DIR="$(cd -- "$(dirname -- "${BASH_SOURCE[0]}")" && pwd)"
head -c 2097153 /dev/zero | tr '\000' 'A' > "$CV_HTTP_REQUEST_DIR/fixtures/oversize.txt"
