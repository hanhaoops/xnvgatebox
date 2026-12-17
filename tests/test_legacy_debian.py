"""Legacy source conversion operates only on Debian's matching stock entries."""
from pathlib import Path
import re
import subprocess
import unittest

ROOT=Path(__file__).resolve().parents[1]

class LegacyDebianTests(unittest.TestCase):
    def convert(self,text,suite='buster'):
        script=(ROOT/'vps/install.sh').read_text()
        program=re.search(r"awk -v suite=\"\$suite\" '(.*?)' \"\$source\"",script,re.S).group(1)
        return subprocess.check_output(['awk','-v','suite='+suite,program],input=text,text=True)

    def test_matching_stock_sources_and_options_are_archived(self):
        original='deb http://deb.debian.org/debian buster main\ndeb [signed-by=/keys/debian.gpg] http://security.debian.org/ buster/updates main\n'
        output=self.convert(original)
        self.assertIn('deb [check-valid-until=no] https://archive.debian.org/debian buster main',output)
        self.assertIn('[check-valid-until=no signed-by=/keys/debian.gpg]',output)
        self.assertIn('https://archive.debian.org/debian-security buster/updates',output)
        self.assertEqual(self.convert(output),output)

    def test_third_party_other_suites_and_comments_are_preserved(self):
        original='# deb http://deb.debian.org/debian buster main\ndeb https://vendor.example/debian buster main\ndeb http://deb.debian.org/debian bullseye main\ndeb http://deb.debian.org.evil.example/debian buster main\n'
        self.assertEqual(self.convert(original),original)
        self.assertIn('https://archive.debian.org/debian bullseye',self.convert(original,'bullseye'))

    def test_archive_never_disables_signature_or_tls_validation(self):
        output=self.convert('deb https://deb.debian.org/debian buster main\n')
        self.assertNotIn('trusted=yes',output)
        self.assertNotIn('allow-insecure',output)
        self.assertIn('https://archive.debian.org/',output)

    def test_bullseye_legacy_security_suite_in_stock_and_already_archived_sources(self):
        for url in ['http://security.debian.org/debian-security', 'https://deb.debian.org/debian-security', 'https://archive.debian.org/debian-security']:
            for kind in ['deb', 'deb-src']:
                original=kind+' [check-valid-until=no signed-by=/keys/debian.gpg] '+url+' bullseye/updates main contrib\n'
                output=self.convert(original,'bullseye')
                self.assertIn('https://archive.debian.org/debian-security bullseye-security main contrib',output)
                self.assertEqual(output.count('check-valid-until=no'),1)
                self.assertIn('signed-by=/keys/debian.gpg',output)
                self.assertEqual(self.convert(output,'bullseye'),output)

    def test_security_suite_fix_leaves_buster_other_suites_and_third_party_unchanged(self):
        for original,suite in [('deb https://archive.debian.org/debian-security buster/updates main\n','buster'),('deb https://archive.debian.org/debian-security bookworm/updates main\n','bullseye'),('deb https://vendor.example/debian-security bullseye/updates main\n','bullseye'),('# deb https://archive.debian.org/debian-security bullseye/updates main\n','bullseye')]:
            self.assertEqual(self.convert(original,suite),original)

if __name__=='__main__':unittest.main()
