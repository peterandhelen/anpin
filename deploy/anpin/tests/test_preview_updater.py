import importlib.util
from pathlib import Path
import unittest
from unittest.mock import patch
spec=importlib.util.spec_from_file_location('preview',Path(__file__).parents[1]/'preview_updater.py')
m=importlib.util.module_from_spec(spec);spec.loader.exec_module(m)
class PreviewUpdaterTests(unittest.TestCase):
 def setUp(self):m.cache=None;m.cache_at=0
 def test_no_release_returns_none(self):
  with patch.object(m,'fetch',return_value=[]):self.assertIsNone(m.latest(True))
 def test_official_or_unvalidated_release_is_ignored(self):
  with patch.object(m,'fetch',return_value=[{'tag_name':'v0.2.28','assets':[]},{'tag_name':'v0.2.27-anpin.2','assets':[]}]):self.assertIsNone(m.latest(True))
 def test_manifest_validation(self):
  tag='v0.2.27-anpin.2';url=f'https://github.com/{m.REPO}/releases/download/{tag}/release-manifest.json'
  release={'tag_name':tag,'assets':[{'name':'release-manifest.json','browser_download_url':url}]}
  manifest={'schema':1,'tag':tag,'image_repository':m.IMAGE,'isolated_validation':'passed','digest':'sha256:'+'a'*64,'source_sha':'b'*40}
  with patch.object(m,'fetch',side_effect=[[release],manifest]):self.assertEqual(m.latest(True)['manifest'],manifest)
  manifest['image_repository']='ghcr.io/attacker/image'
  with patch.object(m,'fetch',side_effect=[[release],manifest]):
   with self.assertRaises(ValueError):m.latest(True)
 def test_version_order_uses_numeric_custom_revision(self):
  self.assertGreater(tuple(map(int,m.TAG.fullmatch('v0.2.27-anpin.10').groups())),tuple(map(int,m.TAG.fullmatch('v0.2.27-anpin.9').groups())))
if __name__=='__main__':unittest.main()
