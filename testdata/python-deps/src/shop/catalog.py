"""Imports orders, which imports this module back: a circular import."""

import json
import os.path

import yaml

from .orders import Order


def load(path):
    with open(os.path.abspath(path)) as f:
        return [Order(**json.loads(row)) for row in yaml.safe_load(f)]
