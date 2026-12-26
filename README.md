# Privacier

### GitHub Repository Description

A Windows x64 Tor privacy client featuring system-wide TCP tunneling, DNS protection, a firewall kill switch, censorship-resistant bridges, onion services, and integrated OnionShare.

---

## About Privacier

**Privacier** is a Windows x64 desktop application designed to make the Tor network and its privacy tools accessible through a unified interface.

It routes supported Windows TCP traffic through Tor, forwards system DNS requests through Tor, provides firewall-based network protection, and integrates tools for browsing, publishing onion services, sharing files, and communicating privately.

Privacier combines Tor connection management, censorship circumvention, browser integration, onion service hosting, and OnionShare into a single application.

## Key Features

- **System-wide Tor Routing:** Routes supported Windows TCP traffic through Tor using Wintun and tun2socks.
- **DNS Protection:** Forwards system DNS requests to Tor instead of relying on ordinary DNS resolution.
- **Firewall Kill Switch:** Uses Windows Filtering Platform (WFP) rules to block unauthorized outgoing traffic and help prevent accidental direct connections.
- **Tor Exit Selection:** Choose a preferred exit country or let Tor select one automatically.
- **Circuit Isolation:** Optionally isolate connections by destination address.
- **Censorship Circumvention:** Supports direct connections, Moat-assisted bridge discovery, and manual bridge configurations, including obfs4, WebTunnel, and meek_lite.
- **Browser Integration:** Detects and launches installed browsers, including Firefox, Chrome, Edge, and Brave, with temporary browser profiles and configurable privacy protections.
- **Tor Directory:** Browse a searchable, categorized directory of Tor services, news outlets, AI services, software downloads, and anti-censorship resources.
- **Onion Service Publishing:** Host a static website from a local folder and make it temporarily accessible through a v3 `.onion` address.
- **Integrated OnionShare:** Send files, receive files, host websites, and chat through OnionShare directly from Privacier.
- **Tor Relay and Bridge Operation:** Operate a non-exit Tor relay or an obfs4 bridge as a separate operating mode.
- **UDP Traffic Rules:** Configure application-specific UDP exceptions for streaming, music, gaming, calls, and custom destinations.
- **Network Recovery:** Includes network restoration and recovery tools for interrupted or failed sessions.
- **Multilingual Interface:** Includes localization resources for 58 language options.

## Privacy and Network Behavior

Privacier is designed to route supported TCP connections and system DNS traffic through Tor. Ordinary UDP, IPv6, and ICMP traffic are blocked by default during client-mode sessions.

Some applications require direct UDP connectivity. Privacier therefore provides configurable UDP exceptions. These connections bypass Tor and expose the user's public IP address to their destinations.

Tor bootstrap and peer connections, as well as certain component downloads and update checks, may also use the physical network.

Users should review their network rules and protection settings before connecting.

## Built For

- Windows x64
- Privacy-conscious users
- Tor network access
- Censorship circumvention
- Onion service publishing
- Private file sharing and communication
- Tor relay and bridge operation

## Technology

Privacier integrates several open-source technologies, including:

- [Tor](https://www.torproject.org/)
- [Wintun](https://www.wintun.net/)
- [tun2socks](https://github.com/xjasonlyu/tun2socks)
- [OnionShare](https://onionshare.org/)

**Privacier — Privacy, connectivity, and Tor tools in one place.**
