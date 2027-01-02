"""IBKR Flex Web Service extractor."""
from __future__ import annotations

import os
import socket
import time
import urllib.error
import urllib.request
import xml.etree.ElementTree as ET

from app.exit_codes import (
    EXIT_BROKER_REFUSED,
    EXIT_NOT_CONFIGURED,
    EXIT_TIMED_OUT,
    EXIT_UNREACHABLE,
    EXIT_UNREADABLE,
    WorkerError,
)
from app.models import Holding, ImportResult

# Use the canonical v3 endpoints. The legacy /Universal/servlet/ paths still
# exist but are degraded — they intermittently return 1001 even when the
# query is healthy, and rate-limit aggressively. The /AccountManagement/
# FlexWebService/ paths are the v3-documented endpoints and behave correctly.
INITIATE_URL = (
    "https://ndcdyn.interactivebrokers.com/AccountManagement/FlexWebService/SendRequest"
    "?t={token}&q={query_id}&v=3"
)
FETCH_URL = (
    "https://gdcdyn.interactivebrokers.com/AccountManagement/FlexWebService/GetStatement"
    "?t={token}&q={ref_code}&v=3"
)

ASSET_CLASS_MAP = {
    "STK": "international_stock",
    "FND": "international_etf",
    "ETF": "international_etf",
    "OPT": "international_option",
    "FUT": "international_future",
    "BOND": "international_bond",
    "CASH": "international_cash",
    "WAR": "international_warrant",
}

MAX_RETRIES = 5
POLL_INTERVAL = 10  # seconds


def _fetch(url: str, timeout: int = 60) -> str:
    with urllib.request.urlopen(url, timeout=timeout) as resp:
        raw = resp.read()
    try:
        return raw.decode("utf-8")
    except UnicodeDecodeError as exc:
        raise WorkerError(EXIT_UNREADABLE) from exc


def _transport_code(exc: BaseException) -> int:
    reason = exc.reason if isinstance(exc, urllib.error.URLError) else exc
    if isinstance(reason, (TimeoutError, socket.timeout)):
        return EXIT_TIMED_OUT
    return EXIT_UNREACHABLE


class IbkrExtractor:
    def __init__(self) -> None:
        self.token = os.environ.get("IBKR_FLEX_TOKEN", "")
        self.query_id = os.environ.get("IBKR_FLEX_QUERY_ID", "")
        if not self.token or not self.query_id:
            raise WorkerError(EXIT_NOT_CONFIGURED)

    def _initiate(self) -> tuple[str, str]:
        # IBKR sometimes returns "Statement could not be generated at this
        # time. Please try again shortly." — retry a few times before failing
        # the whole sync.
        url = INITIATE_URL.format(token=self.token, query_id=self.query_id)
        for attempt in range(1, MAX_RETRIES + 1):
            try:
                raw = _fetch(url)
            except (urllib.error.URLError, OSError) as exc:
                if attempt == MAX_RETRIES:
                    raise WorkerError(_transport_code(exc)) from exc
                time.sleep(POLL_INTERVAL)
                continue
            try:
                root = ET.fromstring(raw)
            except ET.ParseError as exc:
                raise WorkerError(EXIT_UNREADABLE) from exc
            status = root.findtext("Status")
            if status is None:
                raise WorkerError(EXIT_UNREADABLE)
            if status == "Success":
                ref_code = root.findtext("ReferenceCode") or ""
                base_url = root.findtext("Url") or ""
                return ref_code, base_url
            if attempt < MAX_RETRIES:
                time.sleep(POLL_INTERVAL)
        raise WorkerError(EXIT_BROKER_REFUSED)

    def _fetch_report(self, ref_code: str) -> str:
        url = FETCH_URL.format(token=self.token, ref_code=ref_code)
        unreadable = False
        for attempt in range(1, MAX_RETRIES + 1):
            try:
                raw = _fetch(url)
            except (urllib.error.URLError, OSError) as exc:
                if attempt == MAX_RETRIES:
                    raise WorkerError(_transport_code(exc)) from exc
                time.sleep(POLL_INTERVAL)
                continue
            if "<FlexQueryResponse" in raw:
                return raw
            try:
                root = ET.fromstring(raw)
            except ET.ParseError:
                unreadable = True
            else:
                unreadable = False
                status = root.findtext("Status")
                if status == "Success":
                    return raw
                error = root.findtext("ErrorMessage") or ""
                if "not ready" not in error.lower() and attempt == MAX_RETRIES:
                    raise WorkerError(EXIT_BROKER_REFUSED)
            if attempt < MAX_RETRIES:
                time.sleep(POLL_INTERVAL)
        raise WorkerError(EXIT_UNREADABLE if unreadable else EXIT_BROKER_REFUSED)

    def _parse(self, xml_str: str) -> list[Holding]:
        root = ET.fromstring(xml_str)
        holdings: list[Holding] = []
        for pos in root.iter("OpenPosition"):
            symbol = pos.get("symbol", "").strip()
            if not symbol:
                continue
            asset_class_raw = pos.get("assetClass", "STK")
            sub_category = pos.get("subCategory", "").upper()
            # IBKR classifies ETFs under assetClass=STK; subCategory=ETF identifies them
            if sub_category == "ETF":
                asset_type = "international_etf"
            else:
                asset_type = ASSET_CLASS_MAP.get(asset_class_raw, f"international_{asset_class_raw.lower()}" if asset_class_raw else "international_stock")
            quantity = float(pos.get("position") or pos.get("quantity") or 0)
            cost_basis = float(pos.get("costBasisMoney") or 0)
            avg_price = (cost_basis / quantity) if quantity else 0.0
            currency = pos.get("currency", "USD")
            description = pos.get("description", "")
            holdings.append(Holding(
                ticker=symbol,
                quantity=quantity,
                average_price=avg_price,
                broker="ibkr",
                asset_type=asset_type,
                currency=currency,
                company_name=description or None,
            ))
        return holdings

    def import_portfolio(self) -> ImportResult:
        ref_code, _base_url = self._initiate()
        xml_str = self._fetch_report(ref_code)
        try:
            holdings = self._parse(xml_str)
        except (ET.ParseError, ValueError) as exc:
            raise WorkerError(EXIT_UNREADABLE) from exc
        return ImportResult(holdings=holdings, source="ibkr")
