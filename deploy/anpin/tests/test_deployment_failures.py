import importlib.util
import json
from pathlib import Path
import tempfile
import unittest
from unittest.mock import patch, MagicMock

spec = importlib.util.spec_from_file_location('controller', Path(__file__).parents[1] / 'controller.py')
c = importlib.util.module_from_spec(spec)
spec.loader.exec_module(c)

class DeploymentFailures(unittest.TestCase):
    def exercise(self, fail_health=False, fail_reload=False):
        with tempfile.TemporaryDirectory() as td:
            root = Path(td)
            upstream = root/'active';upstream.write_text('server 127.0.0.1:18081;\n')
            app = root/'app';app.write_text('test')
            cfg = root/'config'
            cfg.write_text(json.dumps({'production_enabled':True,'mixed_version_compatibility_verified':True,
                'image_repository':'ghcr.io/peterandhelen/anpin','slots':{'blue':18081,'green':18082},
                'backup_receipt':'ignored','database_scope':'test','backup_max_age_seconds':100,
                'app_config':str(app),'nginx_upstream_file':str(upstream),'signing_identity_regexp':'test',
                'docker_network':'test','public_health_url':'https://example.test/health'}))
            calls=[];reloads=0
            def command(*args):
                nonlocal reloads
                calls.append(args)
                if args[:3]==('docker','image','inspect'):
                    return json.dumps([{'Config':{'Labels':{'org.opencontainers.image.revision':'b'*40}}}])
                if args==('systemctl','reload','nginx'):
                    reloads+=1
                    if fail_reload and reloads==1:raise RuntimeError('injected reload failure')
                return ''
            def health(port, **kw):
                if fail_health and port==18082:raise RuntimeError('injected candidate failure')
            with patch.object(c,'CONFIG',cfg),patch.object(c,'STATE',root/'state'),patch.object(c,'trusted_file',side_effect=Path),patch.object(c,'backup_receipt',return_value='verified'),patch.object(c.os,'geteuid',return_value=0),patch.object(c,'run',side_effect=command),patch.object(c,'health',side_effect=health),patch.object(c.subprocess,'run'):
                with self.assertRaises(RuntimeError):c.deploy('sha256:'+'a'*64,'b'*40,True)
            self.assertEqual(upstream.read_text(),'server 127.0.0.1:18081;\n')
            self.assertFalse((root/'state'/'last-deployment.json').exists())
            return calls
    def test_unhealthy_candidate_does_not_switch(self):
        calls=self.exercise(fail_health=True)
        self.assertNotIn(('systemctl','reload','nginx'),calls)
    def test_reload_failure_restores_previous_upstream(self):
        calls=self.exercise(fail_reload=True)
        self.assertEqual(calls.count(('systemctl','reload','nginx')),2)

if __name__=='__main__':unittest.main()
