#!/bin/bash
# Waits until something is finished instead of sleeping a guessed number of seconds; for the
# commands agents write in WSL while testing on Windows. When to use it, and when a fixed
# pause has to stay: docs/windows.md, "测试".
#
#   waitfor.sh -t 120 -f run.log -m '^FINISHED' [-x '^(FAIL|panic)'] [-p pid | -w pid]
#   waitfor.sh -t 30 -c 'test -s out.json' [-p pid | -w pid]
#
#   -t  the longest to wait, in seconds: the length of the pause this replaces, or more
#   -f  the file the work writes, and
#   -m  the line in it that says it is done (extended regular expression)
#   -x  a line in it that says it went wrong
#   -c  a command instead of -f and -m, which succeeds once it is done
#   -p  the process that does the work, in WSL
#   -w  the same, in Windows
#   -i  seconds between looks: 1, at least 0.5
#
# The mark has to come from this run: delete the old file first, or write to a new one.
#
# Ends with 0 only when the mark is there. 2: wrong options; 3: the process ended without the
# mark; 4: the time ran out; 5: the line of -x is there. The last line printed says which.
limit='' file='' mark='' bad='' try='' pid='' winpid='' every=1
usage() { echo "waitfor: $1" >&2; sed -n '6,7s/^# *//p' "$0" >&2; exit 2; }
while getopts 't:f:m:x:c:p:w:i:' o; do
	case $o in
	t) limit=$OPTARG ;; f) file=$OPTARG ;; m) mark=$OPTARG ;; x) bad=$OPTARG ;; c) try=$OPTARG ;;
	p) pid=$OPTARG ;; w) winpid=$OPTARG ;; i) every=$OPTARG ;; *) usage "unknown option" ;;
	esac
done
shift $((OPTIND - 1))
[ $# = 0 ] || usage "left over: $*"
[[ $limit =~ ^[1-9][0-9]*$ ]] || usage "-t takes whole seconds"
[[ $every =~ ^(0?\.[5-9][0-9]*|[1-9][0-9]*(\.[0-9]+)?)$ ]] || usage "-i takes 0.5 or more"
[[ $pid$winpid =~ ^[0-9]*$ ]] || usage "-p and -w take a process number"
if [ -n "$try" ]; then
	[ -z "$file$mark$bad" ] || usage "-c goes without -f, -m and -x"
else
	[ -n "$file" ] && [ -n "$mark" ] || usage "say what to wait for: -f and -m, or -c"
fi
for re in "$mark" "$bad"; do
	grep -E -e "$re" < /dev/null > /dev/null 2>&1
	[ $? -le 1 ] || usage "not a regular expression: $re"
done

# Run a command bounded by $1 seconds; returns 124 if time ran out.
run_bounded() {
	local secs=$1; shift
	[ "$secs" -gt 0 ] || return 124
	if command -v timeout > /dev/null 2>&1; then
		timeout -k 2 "$secs" "$@"
		return $?
	fi
	"$@" &
	local child=$!
	(
		trap 'kill "$sp" 2> /dev/null; exit 0' TERM
		sleep "$secs" &
		sp=$!
		wait "$sp" 2> /dev/null
		kill "$child" 2> /dev/null
		sleep 2 &
		sp=$!
		wait "$sp" 2> /dev/null
		kill -9 "$child" 2> /dev/null
	) &
	local killer=$!
	wait "$child" 2> /dev/null
	local rc=$?
	kill "$killer" 2> /dev/null
	wait "$killer" 2> /dev/null
	if [ "$SECONDS" -ge "$limit" ] && [ "$rc" -ge 128 ]; then
		return 124
	fi
	return "$rc"
}

remaining() {
	local r=$((limit - SECONDS))
	if [ "$r" -gt 0 ]; then printf '%d' "$r"; else printf '0'; fi
}

# The file as UTF-8 lines: what PowerShell's > writes is UTF-16, and Windows ends lines with CR.
text() {
	[ -f "$file" ] || return 0
	if [ "$(head -c 2 "$file" | od -An -tx1 | tr -d ' \n')" = fffe ]; then
		iconv -f UTF-16 -t UTF-8 "$file" 2> /dev/null
	else
		cat "$file"
	fi | tr -d '\r'
}
# Not grep -q: it ends at the first match, and the pipe's writer with it.
has() { text | grep -aE -e "$1" > /dev/null; }
finished() {
	local rem=$1
	if [ -n "$try" ]; then
		run_bounded "$rem" bash -c "$try" > /dev/null 2>&1 < /dev/null
	else
		has "$mark"
	fi
}
# Whether the process is known to have ended; a question nobody answered is not a yes.
gone() {
	local rem=$1 s
	if [ -n "$pid" ]; then
		s=$(ps -o stat= -p "$pid" 2> /dev/null)
		case $s in '' | Z*) return 0 ;; esac
	fi
	if [ -n "$winpid" ]; then
		s=$(run_bounded "$rem" /mnt/c/Windows/System32/tasklist.exe /NH /FO CSV /FI "PID eq $winpid" 2> /dev/null < /dev/null | tr -d '\r') || return 1
		[ -n "$s" ] && ! printf '%s' "$s" | grep -a "\"$winpid\"" > /dev/null && return 0
	fi
	return 1
}
say() { echo "waitfor: $1 after $((SECONDS)) s"; }

SECONDS=0 first=yes
while :; do
	rem=$(remaining)
	if [ "$rem" -le 0 ]; then say 'TIME IS UP, not done'; exit 4; fi
	gone "$rem"; ended=$? # asked before the look: what it wrote last is still seen
	if [ "$SECONDS" -ge "$limit" ]; then say 'TIME IS UP, not done'; exit 4; fi
	if [ -n "$bad" ] && has "$bad"; then
		text | grep -aE -m 3 -e "$bad"
		say 'FAILED, the work says so,'; exit 5
	fi
	rem=$(remaining)
	if [ "$rem" -le 0 ]; then say 'TIME IS UP, not done'; exit 4; fi
	finished "$rem"; fin=$?
	if [ "$fin" -eq 124 ] || [ "$SECONDS" -ge "$limit" ]; then
		say 'TIME IS UP, not done'; exit 4
	fi
	if [ "$fin" -eq 0 ]; then
		# A log left by the run before says so too (it happened on 2026-12-26: the program still had it open).
		[ -n "$first" ] && [ -n "$file" ] && echo "waitfor: the mark was there at the first look; the file was written $(($(date +%s) - $(date -r "$file" +%s))) s ago: is it this run's?"
		say 'done'; exit 0
	fi
	first=''
	if [ "$ended" = 0 ]; then say 'STOPPED, the process ended without the mark,'; exit 3; fi
	rem=$(remaining)
	if [ "$rem" -le 0 ]; then say 'TIME IS UP, not done'; exit 4; fi
	step=$(awk -v e="$every" -v r="$rem" 'BEGIN { print (e < r) ? e : r }')
	sleep "$step"
done
