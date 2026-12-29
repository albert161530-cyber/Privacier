# OnionShare inside Privacier

The worker imports the official OnionShare 2.7.3 web application, copyright Micah Lee and contributors. OnionShare and the worker are available under the GNU General Public License version 3 or any later version. See COPYING.txt. The unpacked Python sources, templates and static assets are under packages/onionshare_cli. The worker uses the web layer directly. Privacier manages Tor, private client access and the Windows interface. This integration is independent of the OnionShare project.

The runtime includes the CPython embeddable distribution for Windows, Stem and the runtime libraries listed in runtime.lock.json. Original binary artifacts, exact hashes and corresponding upstream source download URLs are in that file. See LICENSE.txt, packages/stem/LICENSE, and the individual distribution metadata and licenses inside packages. Both worker.py and package.py are supplied in source form. Run the build script in the source distribution to reproduce the runtime. The application never installs these packages into the system interpreter.

* [OnionShare source and credits](https://github.com/onionshare/onionshare)
* [OnionShare 2.7.3](https://pypi.org/project/onionshare-cli/2.7.3/)
* [Python for Windows](https://www.python.org/downloads/windows/)
* [Tor control protocol](https://spec.torproject.org/control-spec/commands.html#add_onion)
