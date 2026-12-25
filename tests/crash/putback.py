"""The settings of the tests (tests/settings.py), put back after a crash test:
set_up (ops.py), record.py's callers and a judged server assign them for good,
as each of their runs is a process of its own, and a test that calls them isn't.
A test module that reaches them imports the fixture, which is all it takes."""

import pytest

from tests import settings


@pytest.fixture(autouse=True)
def settings_put_back():
    before = dict(vars(settings))
    yield
    for name in vars(settings).keys() - before.keys():
        delattr(settings, name)
    for name, value in before.items():
        setattr(settings, name, value)
