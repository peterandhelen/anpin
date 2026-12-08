import importlib.util
import json
import os
from pathlib import Path
import tempfile
import unittest
from unittest.mock import patch

spec = importlib.util.spec_from_file_location('controller', Path(__file__).parents[1] / 'controller.py')
c = importlib.util.module_from_spec(spec)
spec.loader.exec_module(c)

class ControllerTests(unittest.TestCase):
    def test_digest_is_pinned_to_configured_repository(self):
        digest = 'sha256:' + 'a' * 64
        self.assertEqual(c.image_reference('ghcr.io/peterandhelen/anpin', digest), 'ghcr.io/peterandhelen/anpin@' + digest)
        for repo, value in [('../../evil', digest), ('ghcr.io/attacker/image', digest), ('ghcr.io/peterandhelen/anpin', 'latest')]:
            with self.assertRaises(ValueError): c.image_reference(repo, value)

    def test_only_exact_known_active_slot_is_accepted(self):
        slots = {'blue': 18081, 'green': 18082}
        self.assertEqual(c.select_slot('server 127.0.0.1:18081;\n', slots), 'green')
        with self.assertRaises(ValueError): c.select_slot('server attacker:80;\n', slots)

    def test_untrusted_config_and_expired_backup_fail_closed(self):
        with tempfile.TemporaryDirectory() as td:
            p = Path(td) / 'receipt.json'
            p.write_text(json.dumps({'database_scope':'prod','restore_verified':True,'completed_at':1,'sha256':'a'*64,'backup_id':'b1'}))
            with self.assertRaises(ValueError): c.backup_receipt(p, 'prod', 30)

    def test_backup_receipt_requires_same_scope_verified_restore(self):
        with tempfile.TemporaryDirectory() as td:
            p = Path(td) / 'receipt.json'
            p.write_text(json.dumps({'database_scope':'prod','restore_verified':True,'completed_at':__import__('time').time(),'sha256':'a'*64,'backup_id':'b1'}))
            with patch.object(c, 'trusted_file', return_value=p):
                self.assertEqual(len(c.backup_receipt(p, 'prod', 300)), 64)
                with self.assertRaises(ValueError): c.backup_receipt(p, 'other', 300)

    def test_atomic_switch_file(self):
        with tempfile.TemporaryDirectory() as td:
            p = Path(td) / 'active.inc';p.write_text('old')
            c.atomic_write(p, 'new')
            self.assertEqual(p.read_text(), 'new')
            self.assertFalse(Path(td, 'active.inc.anpin-tmp').exists())

if __name__ == '__main__': unittest.main()
