# Auto deploy

A push to `main` runs CI. When the tests pass, CI publishes `ghcr.io/dchya24/dwara:main`.
A systemd timer on the VPS pulls it within about a minute. GitHub holds no key to the VPS.

## One-time setup on the VPS

The package must be public (GitHub > Packages > dwara > Package settings), or run
`sudo docker login ghcr.io` with a `read:packages` token.

In `/opt/dwara/docker-compose.override.yml`, add under `services: dwara:`:

```yaml
    image: ${DWARA_IMAGE:-ghcr.io/dchya24/dwara:main}
```

Then, from a copy of this folder on the VPS:

```sh
sudo install -m 755 dwara-update.sh /usr/local/bin/dwara-update
sudo install -m 644 dwara-update.service dwara-update.timer /etc/systemd/system/
sudo systemctl daemon-reload
sudo systemctl enable --now dwara-update.timer
```

## Day to day

- Log: `journalctl -u dwara-update -n 50`
- Pause: `sudo systemctl stop dwara-update.timer`
- Only the image is updated. Changes to `docker-compose.yml` must be copied to `/opt/dwara` by hand.
- A rollback restores the image, not the database in the `dwara-data` volume.
