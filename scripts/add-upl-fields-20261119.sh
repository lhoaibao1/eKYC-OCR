#!/usr/bin/env bash
# VPBank UPL (owner, 2026-11-19): the partner now returns sub1–sub9 (Product Type, Processing Type, Lead Status, Sub
# Status, LOS ID, Loan Acctno, Loan Disb Amount, UTM Campaign, UTM Content). Adds 9 report fields to the unit's list
# (Cài đặt → Trường báo cáo; nothing existing is changed) and maps them on config/projects/VPBANK-UPL.json; Lý do
# becomes reject_reason. Backs up both first to data/backup-fields-20261119/. Run once from the repo root:
#   scripts/add-upl-fields-20261119.sh
# Already applied on UAT (/opt/3rdvn-uat) the same day.
set -euo pipefail
cd "$(dirname "$0")/.."
python3 scripts/add-upl-fields-20261119.py data/hub.sqlite config/projects/VPBANK-UPL.json data/backup-fields-20261119
echo "Xong. Backup: data/backup-fields-20261119/"
