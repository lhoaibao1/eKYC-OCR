#!/bin/bash
set -euo pipefail
# Rollback NEW SaaS API/worker only. Does not touch PM2 or the hub.
cd /opt/3rdvn-affiliate-saas
api_pid=$(ss -ltnp | sed -n "s/.*127.0.0.1:3410.*pid=\([0-9]*\).*/\1/p" | head -1)
worker_pid=$(ss -ltnp | sed -n "s/.*127.0.0.1:3411.*pid=\([0-9]*\).*/\1/p" | head -1)
if [ -n "$api_pid" ]; then kill "$api_pid" || true; sleep 1; fi
if [ -n "$worker_pid" ]; then kill "$worker_pid" || true; sleep 1; fi
cp -a "/opt/3rdvn-affiliate-saas/rollback/20260926T1235Z/api" /opt/3rdvn-affiliate-saas/bin/api
cp -a "/opt/3rdvn-affiliate-saas/rollback/20260926T1235Z/worker" /opt/3rdvn-affiliate-saas/bin/worker
chmod 700 /opt/3rdvn-affiliate-saas/bin/api /opt/3rdvn-affiliate-saas/bin/worker
cd /opt/3rdvn-affiliate-saas
nohup ./bin/api >/tmp/saas-api.rollback.log 2>&1 &
nohup ./bin/worker >/tmp/saas-worker.rollback.log 2>&1 &
echo rolled_back
