#!/usr/bin/env bash
# usage: run_agy.sh <name> [model] — runs agy inside the scratch workspace copy
WS=/tmp/claude-1000/-home-sysadmin-webkit/1a37f76d-bdc7-4d83-8189-ae600dacccc7/scratchpad/ws
cd "$WS"
n=$1; model=${2:-gemini-4-neon-high}
p="$(cat /home/sysadmin/webkit/.orch/COMMON.md | sed "s#/home/sysadmin/webkit#$WS#g")

---
# Nhiệm vụ của bạn ($n)
$(cat /home/sysadmin/webkit/.orch/prompts/$n.md)"
agy -p "$p" --model "$model" --settings /home/sysadmin/webkit/.orch/agy-settings.json > /home/sysadmin/webkit/.orch/logs/$n.log 2>&1
echo "exit=$?" >> /home/sysadmin/webkit/.orch/logs/$n.log
