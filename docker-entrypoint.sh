#!/bin/sh
set -eu

if [ -f /app/data/shop.sqlite3 ]; then
  data_owner=$(stat -c '%u:%g' /app/data/shop.sqlite3)
else
  data_owner=$(stat -c '%u:%g' /app/data)
fi

exec su-exec "$data_owner" /app/srm-auto-repair-shop
