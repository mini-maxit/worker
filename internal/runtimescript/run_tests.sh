#!/usr/bin/env bash

set -o pipefail
shopt -s nullglob

# Leftover solutions are killed with `kill -1`, which reaches every process of the user outside a container.
if (( $$ != 1 )); then
  echo "ERROR: this script must be the main process of a container" >&2
  exit 1
fi

# sanity checks for required env vars
if [[ -z "${RUN_CMD:-}" ]]; then
  echo "ERROR: RUN_CMD must be set" >&2
  exit 1
fi

if [[ -z "${INPUT_FILES:-}" ]]; then
  echo "ERROR: INPUT_FILES must be set" >&2
  exit 1
fi

if [[ -z "${USER_OUTPUT_FILES:-}" ]]; then
  echo "ERROR: USER_OUTPUT_FILES must be set" >&2
  exit 1
fi

if [[ -z "${USER_EXEC_RESULT_FILES:-}" ]]; then
  echo "ERROR: USER_EXEC_RESULT_FILES must be set" >&2
  exit 1
fi

if [[ -z "${USER_ERROR_FILES:-}" ]]; then
  echo "ERROR: USER_ERROR_FILES must be set" >&2
  exit 1
fi

if [[ -z "${OUTPUT_LIMIT_KB:-}" ]]; then
  echo "ERROR: OUTPUT_LIMIT_KB must be set" >&2
  exit 1
fi

# A compiled solution takes two runs of the container. The first only compiles and exits with 10; the worker then
# lowers the memory limit and starts the container again, which finds the marker and goes on to the tests.
compiled_marker=/tmp/.compiled

if [[ "${REQUIRES_COMPILATION:-}" == "true" && ! -f "$compiled_marker" ]]; then
  if [[ -z "${COMPILE_CMD:-}" ]]; then
    echo "ERROR: COMPILE_CMD must be set when REQUIRES_COMPILATION is true" >&2
    exit 1
  fi
  if [[ -z "${SOURCE_FILE:-}" ]]; then
    echo "ERROR: SOURCE_FILE must be set when REQUIRES_COMPILATION is true" >&2
    exit 1
  fi
  if [[ -z "${EXEC_FILE:-}" ]]; then
    echo "ERROR: EXEC_FILE must be set when REQUIRES_COMPILATION is true" >&2
    exit 1
  fi
  if [[ -z "${COMPILE_ERR_FILE:-}" ]]; then
    echo "ERROR: COMPILE_ERR_FILE must be set when REQUIRES_COMPILATION is true" >&2
    exit 1
  fi

  read -r -a compile_cmd <<< "$COMPILE_CMD"

  echo "Compiling: ${compile_cmd[@]}"

  # Run compilation and capture stderr
  if ! "${compile_cmd[@]}" 2> "${COMPILE_ERR_FILE}"; then
    echo "Compilation failed. Error details saved to ${COMPILE_ERR_FILE}"

    # Intenially exit with 0 as this is not treated as a container failure,
    # compilation errors are handled separately in the pipeline by inspecting the compile error file.
    exit 0
  fi

  # Check if executable was created
  if [[ ! -f "${EXEC_FILE}" ]]; then
    echo "Compilation failed: executable not created" > "${COMPILE_ERR_FILE}"

    # Same as above with
    exit 0
  fi

  # The worker takes anything in this file for a compilation error, and the compiler also writes warnings there.
  : > "${COMPILE_ERR_FILE}"

  # Make executable if needed
  chmod +x "${EXEC_FILE}" 2>/dev/null || true

  : > "$compiled_marker" || exit 1
  exit 10 # constants.ExitCodeCompiled
fi

read -r -a times <<< "$TIME_LIMITS_MS"
read -r -a mems <<< "$MEM_LIMITS_KB"
read -r -a inputs <<< "$INPUT_FILES"
read -r -a user_outputs <<< "$USER_OUTPUT_FILES"
read -r -a user_errors <<< "$USER_ERROR_FILES"
read -r -a exec_results <<< "$USER_EXEC_RESULT_FILES"

# Basic count validations
if (( ${#times[@]} != ${#mems[@]} )); then
  echo "ERROR: TIME_LIMITS and MEM_LIMITS must have same count" >&2
  exit 1
fi

n=${#inputs[@]}
if (( ${#times[@]} != n )); then
  echo "ERROR: TIME/MEM count must match number of INPUT_FILES (${n})" >&2
  exit 1
fi

if (( ${#user_outputs[@]} != n )); then
  echo "ERROR: USER_OUTPUT_FILES count must match number of INPUT_FILES" >&2
  exit 1
fi

if (( ${#user_errors[@]} != n )); then
  echo "ERROR: USER_ERROR_FILES count must match number of INPUT_FILES" >&2
  exit 1
fi

if (( ${#exec_results[@]} != n )); then
  echo "ERROR: USER_EXEC_RESULT_FILES count must match number of INPUT_FILES" >&2
  exit 1
fi

# Ensure all input files exist before running
missing=0
for f in "${inputs[@]}"; do
  if [[ ! -f "$f" ]]; then
    echo "ERROR: input file not found: $f" >&2
    missing=1
  fi
done
if (( missing )); then
  exit 1
fi

# Solutions run under nofork. Where it cannot restrict them, fail the submission instead of blaming each test.
if ! nofork true; then
  echo "ERROR: nofork cannot restrict processes on this host" >&2
  exit 1
fi

for idx in "${!inputs[@]}"; do
  testno=$((idx+1))
  infile="${inputs[idx]}"
  tlimit_ms=${times[idx]}
  mlimit_kb=${mems[idx]}

  out="${user_outputs[idx]}"
  err="${user_errors[idx]}"
  exec_result="${exec_results[idx]}"

  # create parent directories if necessary
  mkdir -p "$(dirname "${out}")"
  mkdir -p "$(dirname "${err}")"
  mkdir -p "$(dirname "${exec_result}")"

  # run in subshell to isolate failure
  (
    # temp file to store peak memory from /usr/bin/time
    peak_mem_file=$(mktemp)

    tlimit_s=$(awk "BEGIN {print ${tlimit_ms}/1000}")

    # Run the command with timeout and track peak memory usage
    hard_kb=$(( mlimit_kb + mlimit_kb / 10 ))

    # KILL, because a solution can ignore TERM.
    start_ns=$(date +%s%N)
    timeout --signal=KILL "${tlimit_s}s" \
      /usr/bin/time -q -f "%M" -o "$peak_mem_file" \
      bash -lc "ulimit -f ${OUTPUT_LIMIT_KB}; ulimit -Sv ${mlimit_kb}; ulimit -Hv ${hard_kb}; exec nofork ${RUN_CMD}" \
      < "$infile" > "$out" 2> "$err"
    code=$?
    # A solution can leave the process group that timeout kills. Left running, it could use up the process limit,
    # so this script could not start the commands below, and slow down the next test.
    kill -KILL -1 2>/dev/null
    end_ns=$(date +%s%N)

    peak_kb=0
    if [[ -s "$peak_mem_file" ]]; then
      peak_kb=$(<"$peak_mem_file")
    fi
    rm -f "$peak_mem_file"

    duration_ns=$((end_ns - start_ns))
    if (( code == 137 && duration_ns >= tlimit_ms * 1000000 )); then
      code=143 # constants.ExitCodeTimeLimitExceeded
    elif (( $(stat -c %s "$out") >= OUTPUT_LIMIT_KB * 1024 || $(stat -c %s "$err") >= OUTPUT_LIMIT_KB * 1024 )); then
      # Some languages ignore the signal that ulimit -f sends and exit with a code of their own.
      code=153 # constants.ExitCodeOutputTooLong
    fi
    duration_sec=$(awk "BEGIN {printf \"%.6f\", ${duration_ns}/1000000000}")

    # Write exit code, duration, and peak memory (KB) to exec result file
    echo "$code $duration_sec $peak_kb" > "${exec_result}"
  )
done

exit 0
