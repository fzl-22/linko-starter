#!/usr/bin/env bash

set -euo pipefail

iterations=${1:-1000}
base_url=${BASE_URL:-http://localhost:8899}

short_code=$(curl -sS -u frodo:ofTheNineFingers -X POST -d "url=${base_url}/" "${base_url}/api/shorten")

for ((i = 1; i <= iterations; i++)); do
  curl -sS "${base_url}/${short_code}" > /dev/null
  if (( i % 100 == 0 )); then
    echo "Completed $i requests"
  fi
done
