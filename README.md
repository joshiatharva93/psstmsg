# psst

Send self-destructing secret messages in Slack.

`/psst the wifi password is hunter2`

Everyone in the channel sees an envelope. The first person to open it reads the message privately (an ephemeral message only they can see), and the message is deleted for good. Unopened messages expire after 7 days by default (up to 30 days). Type `/psst` with no text to open a form where you can pick the expiry date.

Website: [psstmsg.com](https://psstmsg.com)

## How it keeps secrets secret

- Each message is encrypted with AES-GCM using a random key that is **never stored on the server**. The key only lives in the Slack button you click.
- The server stores only the encrypted text, under a hash of that key, so the stored data alone can't be decrypted.
- Reading a message deletes it in the same step (Redis `GETDEL`), so it can only be read once, even if two people click at the same moment.
- Unread messages expire automatically (Redis TTL).

## Development

See [DEVELOPMENT.md](DEVELOPMENT.md).

## Credits

psst is a fork of [neufeldtech/secretmessage-go](https://github.com/neufeldtech/secretmessage-go) by Jordan Neufeld. Its hosted service (secretmessage.xyz) is shutting down at the end of 2026.

## License

Psst is licensed under the **GNU Affero General Public License v3.0** ([LICENSE](LICENSE)). If you run a modified version as a network service, the AGPL requires you to offer your users its source code.

Psst started as a fork of [secretmessage-go](https://github.com/neufeldtech/secretmessage-go) by Jordan Neufeld, which is MIT-licensed. That code, and Psst changes published before 2026-12-30, remain available under the MIT license and keep their notice in [LICENSE-MIT](LICENSE-MIT). Code added from 2026-12-30 on is AGPL-3.0 only, and the project as a whole is distributed under the AGPL.

## Name and branding

The licenses above cover the source code. They do not cover the "Psst" name, the Psst logo, or the content of the psstmsg.com website in `site/`. Forks are welcome, but please run them under a different name.
