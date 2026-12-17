# Generic FDO Client

A configurable FDO (Fido Device Onboard) client that allows users to define custom handlers for sysconfig parameters and payload files through YAML configuration.

## Features

- **YAML-based Configuration**: Easy-to-read configuration files
- **Template-based Command Execution**: Flexible command templates with variable substitution
- **Sysconfig Parameter Handling**: Map sysconfig keys to custom commands
- **Payload MIME Type Handling**: Handle different payload types with specific commands
- **Error Reporting**: Comprehensive error reporting back to FDO server
- **Graceful Fallback**: Automatic fallback to default handlers if configuration fails
- **Safe Defaults**: Uses echo commands by default for safety

## Quick Start

### 1. Configuration

Create a configuration file (e.g., `config_generic.yaml`):

```yaml
# Generic Handler Configuration
handlers:
  # SysConfig handlers - map parameter names to command templates
  sysconfig:
    hostname:
      command: "echo 'Setting hostname to: {value}'"
      enabled: true
    timezone:
      command: "echo 'Setting timezone to: {value}'"
      enabled: true
    ntp-server:
      command: "echo 'Setting NTP server to: {value}'"
      enabled: true
    locale:
      command: "echo 'Setting locale to: {value}'"
      enabled: true

  # Payload handlers
  payload:
    # Temporary directory for payload files
    temp_dir: "/tmp/fdo_payloads"
    
    # Default action if no specific handler matches
    default_action: "reject"  # Options: "reject", "accept", "require_handler"
    
    # MIME type specific handlers
    mime_types:
      application/octet-stream:
        enabled: true
        destination: "/var/lib/fdo/payloads/{name}"
        command: "echo 'Processed binary payload: {filename} ({size} bytes)'"
        
      application/json:
        enabled: true
        command: "echo 'Processing JSON payload: {filename}'"
        
      text/plain:
        enabled: true
        command: "echo 'Processing text payload: {filename}'"
```

### 2. Run Demo

Test the handler system without connecting to an FDO server:

```bash
./fdo-client -demo
```

### 3. Run with FDO Server

Use the generic handlers with a real FDO server:

```bash
./fdo-client -config config_generic.yaml
```

## Configuration Reference

### SysConfig Handlers

```yaml
handlers:
  sysconfig:
    parameter_name:
      command: "template_command"  # Command template with {value} placeholder
      enabled: true/false         # Enable/disable this handler
```

**Template Variables:**
- `{parameter}` - The parameter name (e.g., "hostname")
- `{value}` - The parameter value (e.g., "my-device")

**Examples:**
```yaml
hostname:
  command: "hostname {value}"
  enabled: true

timezone:
  command: "timedatectl set-timezone {value}"
  enabled: true

dns-server:
  command: "echo 'nameserver {value}' >> /etc/resolv.conf"
  enabled: true
```

### Payload Handlers

```yaml
handlers:
  payload:
    temp_dir: "/tmp/fdo_payloads"           # Directory for temporary payload files
    default_action: "reject"                 # Default action for unknown MIME types
    
    mime_types:
      mime/type:
        enabled: true/false                  # Enable/disable this MIME type handler
        destination: "/absolute/path"        # Optional; enables streaming and preserves output
        command: "template_command"          # Optional post-transfer command
```

**Template Variables:**
- `{filename}` - Full path to the temporary or streamed payload file
- `{mimetype}` - The MIME type (e.g., "application/json")
- `{size}` - Payload size in bytes
- `{name}` - Original payload filename

When `destination` is present, chunks are streamed directly to that path without retaining the complete payload in memory. Regular files use a `.partial` file and atomic rename; block devices are written directly. The destination is preserved, and `command` runs only after size and hash verification. Without `destination`, the existing buffered temporary-file behavior is used.

**Examples:**
```yaml
payload:
  temp_dir: "/tmp/fdo_payloads"
  default_action: "reject"
  
  mime_types:
    application/x-cloud-init:
      enabled: true
      command: "cloud-init init --file {filename}"
      
    application/x-shellscript:
      enabled: true
      command: "chmod +x {filename} && {filename}"
      
    application/json:
      enabled: true
      command: "jq . {filename} > /etc/config.json"
```

### Several payloads of one MIME type (packages)

A destination may contain `{name}`, the payload's name from the owner reduced to its last path
element, so several payloads of one type each get their own file, e.g. packages:

```yaml
      application/vnd.debian.binary-package:
        enabled: true
        destination: "/run/fdo/packages/{name}"
```

Names that are empty, `.`, `..` or `/` are refused. When a config accepts no payload type at all
(no enabled MIME type and `default_action` is not `accept`), the endpoint does not advertise
`fdo.payload`, so the owner sends it no payloads (e.g. an in-OS agent that only fetches credentials).

### Provisioned Credentials (fdo.credentials, owner → device)

Passwords and secrets the owner provisions are stored by credential id; ids without an entry are
ignored. The id is the contract between owner and device.

```yaml
credentials:
  provisioned:
    dap-agent-config:                    # credential id
      path: /etc/dap-agent/agent.env     # absolute; written atomically
      mode: "0600"                       # default 0600
      encoding: base64                   # "" = raw bytes, base64 = decode first
```

### Authorized keys (fdo.credentials authorized_key, owner → device)

`authorized_key` credentials (type 6: public key, username, role admin|user|guest,
create_account) are recorded for the OS to apply; without a `dir` they are refused (error result).

```yaml
credentials:
  authorized_keys:
    dir: /run/fdo/authorized-keys   # <id>.pub (key line) + <id>.env (USERNAME, ROLE, CREATE_ACCOUNT, CREDENTIAL_ID)
```

The installer UKIs apply them with `fdo-add-authorized-key` (fdo-uki-build).

### Default Actions

- **`reject`**: Reject unknown payload types (returns error to server)
- **`accept`**: Accept unknown payload types but don't process them
- **`require_handler`**: Reject if no specific handler is configured

## Error Reporting

The handler system provides comprehensive error reporting:

### SysConfig Errors
- **Missing Handler**: "no handler configured for sysconfig parameter: X"
- **Disabled Handler**: "handler disabled for sysconfig parameter: X"
- **Command Execution**: "command execution failed: X"

### Payload Errors
- **Unsupported Type**: "Unsupported payload type: X"
- **No Handler**: "No handler configured for MIME type: X"
- **File Operations**: "Failed to write payload to temp file: X"
- **Handler Execution**: "Handler execution failed: X"

All errors are reported back to the FDO server with appropriate status codes.

### Diagnostic Log Upload

Status codes and one-line messages travel in `payload-result`, which is bounded
by the negotiated ServiceInfo MTU. That is enough to say *that* a handler
failed, but not *why* — the handler's stdout and stderr would otherwise reach
only the device console and be lost on the next reboot, which is exactly when
an operator needs them.

The client therefore tees handler command output into a `DiagnosticCollector`
(`payload_diagnostics.go`), which implements `fsim.LogProvider`. After each
payload is applied, the collected output is offered to the onboarding service
using the `fdo.payload` `payload-log-*` messages — the chunking mechanism run
in reverse, device to owner.

Behaviour:

| Condition | Result |
| --------- | ------ |
| Handler produced no output | Nothing offered |
| Payload succeeded (status 0) | Suppressed unless `SendOnSuccess` is set |
| Payload warned or failed (status 1 / 2) | Offered to the owner |
| Owner does not collect logs | Owner replies `payload-log-ack [false, 5]`; the client proceeds straight to `payload-result` |
| Output exceeds the cap (64 KiB default) | Clipped, and flagged `truncated` on the wire |

Diagnostics are strictly supplementary. A failure to collect, transfer, or
store them never changes the status reported in `payload-result` and never
fails onboarding.

The owner must opt in to receive them. With the reference server that is
`-payload-log-dir <dir>`:

```bash
go run ./cmd server -payload-file config.json -payload-log-dir ./device-logs
```

The collector is wired up automatically for both the generic
(`generic_fsim.go`) and callback-based (`fsim_callbacks.go`) module paths, so
no configuration is required on the client side.

### Report Mode (Standalone Logs)

The logs above only cover what a handler did *while the session was open*.
Often a payload is only staged (an installer config, an install image) and
the real outcome is known later, to another program, after the client has
exited. Report mode returns that: it runs a new TO2 session (credential
reuse) whose only purpose is to send files to the owner as **standalone**
`payload-log-*` transfers (fdo.payload.md "Standalone Diagnostics"). Every
payload the owner offers is rejected at `payload-ack` (reason 3) before any
data is sent, and no other FSIM is offered.

```bash
fdo-endpoint -config /etc/fdo/config.yaml \
    -report /var/log/installer/curtin-install.log -report /tmp/journal.log \
    -report-phase install -report-outcome 2 -report-message "install failed"
```

| Flag | Meaning |
| ---- | ------- |
| `-report <file>` | Send `file` as a standalone log; repeat for several. Enables report mode. An unreadable file is reported as a note rather than failing the run. |
| `-report-phase <label>` | Step the report describes, e.g. `install` |
| `-report-outcome <n>` | `0` success, `1` warning, `2` error, `-1` (default) not stated; sent as the `payload-log-end` status |
| `-report-message <text>` | One-line summary, sent in `payload-log-end` |
| `-report-payload-name`, `-report-payload-version` | Identify the earlier payload this report is about |
| `-report-max-size <bytes>` | Cap per file (default 1 MiB); larger files are truncated and flagged |

The exit status is non-zero unless the owner confirmed it retained every log
(`payload-log-result [0]`), so a hook can retry. With the reference server,
`-payload-log-dir <dir>` enables collection; reports are stored under
`<dir>/<device-guid>/report-<phase>-<ns>.log`, with a `.json` sidecar holding
phase, outcome and payload correlation.

## Safety Features

### Safe Defaults
- Commands use `echo` in the example configuration
- Only explicitly configured commands are executed
- Buffered temporary files and incomplete streamed regular files are automatically cleaned up

### Validation
- Configuration validation on startup
- Absolute path requirement for temp directory
- Template syntax validation
- MIME type validation

### Error Handling
- Graceful fallback to default handlers
- Comprehensive error reporting
- Safe failure modes

## Advanced Usage

### Custom Command Templates

You can use any command template with the available variables:

```yaml
sysconfig:
  custom_param:
    command: "logger 'FDO: Setting {parameter} to {value}'"
    enabled: true

payload:
  mime_types:
    application/zip:
      enabled: true
      command: "unzip -o {filename} -d /opt/deploy/"
```

### Conditional Processing

You can include conditional logic in your commands:

```yaml
sysconfig:
  hostname:
    command: |
      if [ "{value}" != "$(hostname)" ]; then
        echo "Changing hostname from $(hostname) to {value}"
        hostname {value}
      else
        echo "Hostname already set to {value}"
      fi
    enabled: true
```

### Multiple MIME Types

Handle multiple MIME types with the same command:

```yaml
payload:
  mime_types:
    application/json:
      enabled: true
      command: "jq . {filename} > /etc/config.json"
    text/json:
      enabled: true
      command: "jq . {filename} > /etc/config.json"
```

## Building

```bash
go build -o fdo-client .
```

## Testing

Run the built-in demo to test the handler system:

```bash
./fdo-client -demo
```

This will:
1. Load and validate the configuration
2. Test all configured sysconfig handlers
3. Test all configured payload handlers
4. Show a summary of the configuration

## Integration with Existing FDO Setup

The generic handler system integrates seamlessly with existing FDO infrastructure:

1. **Backward Compatible**: Falls back to default handlers if generic config fails
2. **Standard FDO Protocol**: Uses standard FDO sysconfig and payload modules
3. **Error Reporting**: Reports handler errors through standard FDO error mechanisms
4. **Version Support**: Works with both FDO 1.0.1 and 2.0 protocols

## Production Deployment

For production deployment:

1. **Replace Echo Commands**: Replace `echo` commands with actual system commands
2. **Secure Temp Directory**: Use a secure temporary directory with proper permissions
3. **Logging**: Add proper logging for audit purposes
4. **Error Handling**: Implement appropriate error handling for your specific environment
5. **Testing**: Thoroughly test all handler commands in a non-production environment

## Example Production Configuration

```yaml
handlers:
  sysconfig:
    hostname:
      command: "hostnamectl set-hostname {value}"
      enabled: true
    timezone:
      command: "timedatectl set-timezone {value}"
      enabled: true
    dns-server:
      command: |
        echo "nameserver {value}" > /etc/resolv.conf.head
        systemctl restart systemd-resolved
      enabled: true

  payload:
    temp_dir: "/var/lib/fdo/payloads"
    default_action: "reject"
    
    mime_types:
      application/x-cloud-init:
        enabled: true
        command: |
          cp {filename} /var/lib/cloud/instance/user-data
          cloud-init init
          
      application/x-shellscript:
        enabled: true
        command: |
          chmod +x {filename}
          {filename}
```

## Troubleshooting

### Common Issues

1. **Configuration Not Found**: Ensure the config file exists and is readable
2. **Template Syntax Errors**: Check template variable syntax ({variable})
3. **Permission Errors**: Ensure the temp directory is writable
4. **Command Failures**: Test commands manually before adding to configuration

### Debug Mode

Enable debug mode for detailed logging:

```yaml
debug: true
```

### Validation

Use the built-in validation to check your configuration:

```bash
./fdo-client -demo  # Will validate and show configuration
```

## Contributing

To add new handler types or enhance the system:

1. Add new configuration structures in `generic_handlers.go`
2. Implement handler logic in the appropriate functions
3. Add validation rules
4. Update tests and documentation

## License

SPDX-FileCopyrightText: (C) 2024 Intel Corporation
SPDX-License-Identifier: Apache 2.0

### Rendezvous cache (`-rv-cache FILE`, `operation.rv_cache`)

Skip TO1 on repeated runs: if FILE holds an onboarding service URL, the endpoint goes straight to TO2
there (as with `-to2`). If that fails, FILE is deleted and the endpoint runs TO1 as usual. After a
successful TO1/TO2 it saves the URL that worked (only that one, never an untried rendezvous address).
Without the option it always runs TO1. Put FILE on tmpfs (e.g. `/run/fdo/rv-cache`) so it is forgotten at
reboot. Effect: all phases of one installation (installer, reports, first boot) stay on one onboarding
service.

### Status reports (`--status`)

`--status PHASE [--status-state running|done|failed] [--status-progress DONE/TOTAL[/UNIT]] [--status-eta SECONDS]
[--status-message TEXT] [--status-ref NAME]` sends one fdo.payload `payload-status` report (no reply;
fdo-sim chunking-strategy.md "Status Reports") in a report-only session, alone or together with `-report`
logs. Standard phases: downloading, verifying, installing, configuring, rebooting, first-boot, complete.
Combine with `-rv-cache` so repeated reports skip TO1.
