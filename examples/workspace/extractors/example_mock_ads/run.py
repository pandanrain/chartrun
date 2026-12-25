#!/usr/bin/env python3
"""Sample Chartrun script extractor.

Contract:
- Receives --params-json '<json>' on argv.
- Receives datasource secrets via CHARTRUN_SECRET_* environment variables.
- Emits newline-delimited JSON (JSONL) records to stdout matching extractor.yaml schema.
"""

import argparse
import datetime
import json
import sys


def main() -> None:
    parser = argparse.ArgumentParser()
    parser.add_argument("--params-json", default="{}")
    args = parser.parse_args()
    params = json.loads(args.params_json)

    start_str = params.get("start_date", "2026-12-01")
    end_str = params.get("end_date", start_str)
    start = datetime.date.fromisoformat(start_str)
    end = datetime.date.fromisoformat(end_str)

    cur = start
    day_idx = 0
    while cur <= end:
        for channel, base_spend, base_clicks in [
            ("tiktok_ads", 120.5, 420),
            ("fb_ads", 95.0, 310),
        ]:
            row = {
                "dt": cur.isoformat(),
                "channel": channel,
                "spend_usd": round(base_spend + day_idx * 7.25, 2),
                "clicks": base_clicks + day_idx * 15,
            }
            sys.stdout.write(json.dumps(row) + "\n")
        cur += datetime.timedelta(days=1)
        day_idx += 1


if __name__ == "__main__":
    main()
