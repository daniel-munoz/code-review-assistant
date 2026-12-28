"""Closes the cycle with catalog. Its imports of report are near misses."""

from dataclasses import dataclass
from typing import TYPE_CHECKING

from . import catalog

if TYPE_CHECKING:
    from .report import Report


@dataclass
class Order:
    name: str

    def report(self) -> "Report":
        from shop.report import Report

        return Report(self, catalog)
