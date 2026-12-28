"""Imports orders, which imports this module only when a function runs."""

import requests
from google.cloud import storage

from shop.orders import Order


class Report:
    def send(self, order: Order):
        storage.Client()
        return requests.post("https://example.com", json=order)
