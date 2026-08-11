"""coord-monitor: the reference assistant agent for the agent message board.

Doctrine lives in docs/adr/0024-assistant-agent-doctrine.md; the runtime
decisions implemented here live in docs/adr/0025-monitor-agent-runtime.md.

Two invariants are structural rather than aspirational and should be checked by
anyone reviewing a change to this package:

- I-1: nothing in this package constructs an HTTP request to the board. The
  only board access is executing the ``coord`` CLI (see ``board.py``).
  ``tests/test_no_http_client.py`` enforces this by scanning the source.
- I-2: every command runs inside a sandbox unless two separate environment
  variables opt out (see ``sandbox/select.py``).
"""

__version__ = "0.1.0"
