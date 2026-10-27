# Migrating a Python installation

Python installations use `.runtime/` for subscriptions, settings, authentication, scripts, and process records. This runtime directory can be imported into a separate ClashTerminalX installation.

1. Stop the old core using the old installation's own commands.
2. Choose an empty destination with no running core.
3. Import the runtime directory:

   ```bash
   sudo clashtx --home /absolute/path/to/new-instance migrate --from /absolute/path/to/old/.runtime
   ```

4. Review any migration warnings, then start the new instance:

   ```bash
   sudo clashtx --home /absolute/path/to/new-instance start
   ```

The source is preserved. A migration backup is created in the destination. Subscriptions receive independent filenames, and the runtime configuration is regenerated and validated. Process IDs are never imported, and existing unrelated cores are never adopted.

`global_script.js` can be imported. `global_script.py` is backed up without execution; translate its transformations to `main(config)` in `global_script.js`, or use `config/direct.txt` for domain/IP DIRECT rules.

See the [README](../README.md) for current configuration, networking, and update commands.
