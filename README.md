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
The MIT License (MIT)
Copyright (c) 2016 Jordan Neufeld
Copyright (c) 2026 Atharva Joshi

Permission is hereby granted, free of charge, to any person obtaining a copy of this software and associated documentation files (the "Software"), to deal in the Software without restriction, including without limitation the rights to use, copy, modify, merge, publish, distribute, sublicense, and/or sell copies of the Software, and to permit persons to whom the Software is furnished to do so, subject to the following conditions:

The above copyright notice and this permission notice shall be included in all copies or substantial portions of the Software.

THE SOFTWARE IS PROVIDED "AS IS", WITHOUT WARRANTY OF ANY KIND, EXPRESS OR IMPLIED, INCLUDING BUT NOT LIMITED TO THE WARRANTIES OF MERCHANTABILITY, FITNESS FOR A PARTICULAR PURPOSE AND NONINFRINGEMENT. IN NO EVENT SHALL THE AUTHORS OR COPYRIGHT HOLDERS BE LIABLE FOR ANY CLAIM, DAMAGES OR OTHER LIABILITY, WHETHER IN AN ACTION OF CONTRACT, TORT OR OTHERWISE, ARISING FROM, OUT OF OR IN CONNECTION WITH THE SOFTWARE OR THE USE OR OTHER DEALINGS IN THE SOFTWARE.

## Name and branding

The MIT license above covers the source code. It does not cover the "psst" name, the psst logo, or the content of the psstmsg.com website in `site/`. Forks are welcome, but please run them under a different name.
