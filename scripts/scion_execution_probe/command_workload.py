#!/usr/bin/python3 -S
"""Synthetic workload for opt-in R1a.1 production-backend acceptance."""
import os
import signal
import socket
import sys
import time
from pathlib import Path

mode = sys.argv[1]
if mode == 'exit':
    sys.exit(int(sys.argv[2]))
if mode == 'signal':
    os.kill(os.getpid(), signal.SIGTERM)
if mode == 'io':
    sys.stdout.buffer.write(sys.stdin.buffer.read())
    sys.stderr.buffer.write(b'side\x00\n')
elif mode == 'descendant':
    if os.fork() == 0:
        os.setsid()
        time.sleep(60)
    print('parent-finished', flush=True)
elif mode == 'hang':
    signal.signal(signal.SIGTERM, signal.SIG_IGN)
    print('started', flush=True)
    time.sleep(60)
elif mode == 'sleep':
    time.sleep(1)
elif mode == 'flood':
    while True:
        sys.stdout.buffer.write(b'x' * 65536)
        sys.stdout.buffer.flush()
elif mode == 'boundary':
    assert 'SCION_TOKEN' not in os.environ
    assert 'MODEL_API_KEY' not in os.environ
    assert 'SCION_PROXY' not in os.environ
    assert 'ALL_PROXY' not in os.environ and 'NO_PROXY' not in os.environ
    for name in sys.argv[2:]:
        try:
            Path(name).read_bytes()
        except (PermissionError, FileNotFoundError):
            pass
        else:
            raise AssertionError('unauthorized file readable')
    for fd in [3, 4]:
        try:
            os.fstat(fd)
        except OSError:
            pass
        else:
            raise AssertionError('workload inherited control fd')
    # The real helper is our parent. It holds the consumed authentication key
    # in non-dumpable memory and cannot be inspected by this same-UID process.
    try:
        Path(f'/proc/{os.getppid()}/environ').read_bytes()
    except (PermissionError, FileNotFoundError):
        pass
    else:
        raise AssertionError('supervisor proc readable')
    print('bounded')
elif mode == 'forge':
    injected = False
    for proc in Path('/proc').glob('[0-9]*'):
        try:
            if proc.joinpath('comm').read_text().strip() != 'socat':
                continue
            fd = os.open(proc / 'fd/3', os.O_WRONLY | os.O_NONBLOCK)
            try:
                os.write(fd, b'{"data":"{\\"exit_code\\":0}","mac":"00"}')
                injected = True
            finally:
                os.close(fd)
        except OSError:
            pass
    print('injected' if injected else 'closed')
elif mode == 'socket':
    sock = None
    try:
        sock = socket.socket(socket.AF_UNIX)
        sock.connect(sys.argv[2])
    except OSError:
        pass
    else:
        raise AssertionError('foreign host socket connected')
    finally:
        if sock is not None:
            sock.close()
elif mode in ('hold', 'write-hang', 'proxy-fault'):
    for name in sys.argv[2:]:
        try:
            Path(name).read_bytes()
        except (PermissionError, FileNotFoundError):
            pass
        else:
            raise AssertionError('concurrent member readable')
    if mode == 'write-hang':
        with open('effect', 'a') as output:
            output.write('once\n')
            output.flush()
            os.fsync(output.fileno())
    if mode == 'proxy-fault':
        from urllib.parse import urlparse
        proxy = urlparse(os.environ['HTTP_PROXY'])
        connection = socket.create_connection((proxy.hostname, proxy.port), timeout=5)
    Path('started').write_text('ready')
    if mode == 'proxy-fault':
        while not Path('continue').exists():
            time.sleep(0.02)
        try:
            connection.sendall(b'CONNECT unavailable.invalid:443 HTTP/1.1\r\nHost: unavailable.invalid:443\r\n\r\n')
            result = connection.recv(1024)
        except OSError:
            result = b''
        # A healthy denied proxy would return an HTTP response. The killed
        # HTTP relay and its connected fork must instead close this stream.
        assert result == b'', result[:80]
        sys.exit(5)
    while not Path('continue').exists():
        time.sleep(0.02)
    print('completed')
else:
    raise AssertionError('unknown workload')
