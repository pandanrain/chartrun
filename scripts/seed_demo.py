#!/usr/bin/env python3
"""Seed a local demo SQLite e-commerce database for Chartrun quickstart & MCP testing.

Includes realistic orders and synthetic PII fields (phone/email) so developers can
immediately verify Chartrun's SQLGuard read-only protection and MCP PII redaction.
"""

import os
import sqlite3
import sys


def main() -> None:
    db_path = sys.argv[1] if len(sys.argv) > 1 else ".chartrun/demo_ecommerce.db"
    os.makedirs(os.path.dirname(db_path) or ".", exist_ok=True)
    if os.path.exists(db_path):
        os.remove(db_path)

    conn = sqlite3.connect(db_path)
    cur = conn.cursor()

    cur.executescript(
        """
        CREATE TABLE users (
            id INTEGER PRIMARY KEY,
            full_name TEXT NOT NULL,
            email TEXT NOT NULL,
            phone TEXT NOT NULL,
            country TEXT NOT NULL
        );

        CREATE TABLE orders (
            id INTEGER PRIMARY KEY,
            user_id INTEGER NOT NULL,
            dt TEXT NOT NULL,
            channel TEXT NOT NULL,
            status TEXT NOT NULL,
            amount_usd REAL NOT NULL
        );
        """
    )

    cur.executemany(
        "INSERT INTO users (id, full_name, email, phone, country) VALUES (?, ?, ?, ?, ?)",
        [
            (1, "Alice Tan", "alice.tan@example.com", "13800138001", "SG"),
            (2, "Bob Lim", "bob.lim@example.com", "13900139002", "SG"),
            (3, "Carol Ng", "carol.ng@example.com", "13700137003", "US"),
        ],
    )

    cur.executemany(
        "INSERT INTO orders (id, user_id, dt, channel, status, amount_usd) VALUES (?, ?, ?, ?, ?, ?)",
        [
            (101, 1, "2026-12-23", "tiktok", "paid", 280.00),
            (102, 2, "2026-12-23", "tiktok", "paid", 240.00),
            (103, 3, "2026-12-23", "meta", "paid", 340.50),
            (104, 1, "2026-12-24", "tiktok", "paid", 610.00),
            (105, 2, "2026-12-24", "meta", "refunded", 90.00),
            (106, 3, "2026-12-25", "tiktok", "paid", 780.25),
            (107, 1, "2026-12-25", "meta", "paid", 415.00),
        ],
    )

    conn.commit()
    conn.close()
    print(f"Seeded Chartrun demo e-commerce DB at {db_path}")


if __name__ == "__main__":
    main()
