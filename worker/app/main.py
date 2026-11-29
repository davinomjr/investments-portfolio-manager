from __future__ import annotations

import argparse
import json
import sys

from app.ibkr_extractor import IbkrExtractor


def main() -> int:
    parser = argparse.ArgumentParser(description="Portfolio import worker")
    subparsers = parser.add_subparsers(dest="command", required=True)

    ibkr_parser = subparsers.add_parser("import-ibkr", help="Import portfolio from IBKR Flex Web Service")
    ibkr_parser.add_argument("--json", action="store_true")

    args = parser.parse_args()

    try:
        payload = IbkrExtractor().import_portfolio().model_dump()
    except Exception as exc:
        print(str(exc), file=sys.stderr)
        return 1

    if args.json:
        print(json.dumps(payload, ensure_ascii=True))
    else:
        print(payload)
    return 0


if __name__ == "__main__":
    raise SystemExit(main())
