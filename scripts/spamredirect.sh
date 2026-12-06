#!/usr/bin/env bash

set -euo pipefail

iterations=${1:-1000}
base_url=${BASE_URL:-http://localhost:8899}
target_url=${TARGET_URL:-https://example.com}

response=$(curl -sS -w "\n%{http_code}" -u frodo:ofTheNineFingers -X POST --data-urlencode "url=${target_url}" "${base_url}/api/shorten")
http_code=$(tail -n1 <<< "${response}")
body=$(sed '$ d' <<< "${response}")

if [[ "${http_code}" != "201" ]]; then
  echo "Failed to shorten ${target_url} (HTTP ${http_code}): ${body}" >&2
  exit 1
fi

short_code=$(tr -d '[:space:]' <<< "${body}")
echo "Shortened ${target_url} -> ${base_url}/${short_code}"

for ((i = 1; i <= iterations; i++)); do
  curl -fsS "${base_url}/${short_code}" > /dev/null
  if (( i % 100 == 0 || i == iterations )); then
    echo "Completed ${i}/${iterations} requests"
  fi
done
