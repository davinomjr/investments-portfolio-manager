from __future__ import annotations

import argparse
import json
import sys

from app.exit_codes import EXIT_FAILED, WorkerError
from app.ibkr_extractor import IbkrExtractor


def main() -> int:
    parser = argparse.ArgumentParser(description="Portfolio import worker")
    subparsers = parser.add_subparsers(dest="command", required=True)

    ibkr_parser = subparsers.add_parser("import-ibkr", help="Import portfolio from IBKR Flex Web Service")
    ibkr_parser.add_argument("--json", action="store_true")

    args = parser.parse_args()

    # Failure text is never printed: it can hold broker messages. The exit code alone names the cause.
    try:
        payload = IbkrExtractor().import_portfolio().model_dump()
    except WorkerError as exc:
        return exc.code
    except Exception:
        return EXIT_FAILED

    if args.json:
        print(json.dumps(payload, ensure_ascii=True))
    else:
        print(payload)
    return 0


if __name__ == "__main__":
    raise SystemExit(main())
