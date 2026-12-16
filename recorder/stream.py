#!/usr/bin/env python3
"""Stream a recording from a DTCP-IP recorder, falling back to direct HTTP for
recordings whose content encryption mode (E-EMI) is not supported by pydtcpip."""
import asyncio
import queue
import sys
import threading


def pick_resource(recording):
    resource = recording.original_resource
    if resource is not None:
        return resource
    for r in recording.resources:
        if getattr(r.protocol_info, "is_dtcp", False):
            return r
    if recording.resources:
        return recording.resources[0]
    return None


class StreamWriter:
    """Decouples network reads from stdout writes via a bounded queue so that a
    slow/stalled player does not block the DTCP receive loop (which would make
    the recorder time out and truncate the stream)."""

    def __init__(self, loop, stop_event, max_chunks=256):
        self.q = queue.Queue(maxsize=max_chunks)
        self.stop = threading.Event()
        self.loop = loop
        self.stop_event = stop_event
        self.thread = threading.Thread(target=self._run, daemon=True)
        self.thread.start()

    def _run(self):
        while not self.stop.is_set():
            try:
                data = self.q.get(timeout=0.5)
            except queue.Empty:
                continue
            if data is None:
                break
            try:
                sys.stdout.buffer.write(data)
                sys.stdout.buffer.flush()
            except BrokenPipeError:
                self.stop.set()
                try:
                    self.loop.call_soon_threadsafe(self.stop_event.set)
                except Exception:
                    pass
                break

    def write(self, data):
        if self.stop.is_set():
            raise BrokenPipeError
        while True:
            if self.stop.is_set():
                raise BrokenPipeError
            try:
                self.q.put(data, timeout=0.1)
                break
            except queue.Full:
                continue
        if self.stop.is_set():
            raise BrokenPipeError

    def close(self):
        try:
            self.q.put(None)
        except Exception:
            pass
        self.thread.join(timeout=5)


async def main() -> None:
    if len(sys.argv) < 3:
        print("Usage: stream.py <server-url> <recording-id>", file=sys.stderr)
        sys.exit(1)
    url = sys.argv[1]
    recording_id = sys.argv[2]

    try:
        from pydtcpip import DLNAClient, DTCPClient, DeviceStore
        from pydtcpip.dtcp.pcp import decrypt_packet as _original_decrypt_packet, ProtectedPacket, PCP_HEADER_SIZE
        import pydtcpip.dtcp.pcp as _pcp_module

        def _patched_decrypt_packet(packet, exchange_key):
            if packet.encryption_mode == 0 and packet.cipher_algorithm == 0:
                # E-EMI 0x0: content is in cleartext, just strip PCP header
                return packet.wire_bytes[PCP_HEADER_SIZE:PCP_HEADER_SIZE + packet.content_length]
            return _original_decrypt_packet(packet, exchange_key)

        _pcp_module.decrypt_packet = _patched_decrypt_packet
        # Patch the name in client module (imported by value)
        import pydtcpip.client as _client_module
        _client_module.decrypt_packet = _patched_decrypt_packet
    except ImportError:
        print("pydtcpip is not installed", file=sys.stderr)
        sys.exit(1)

    store = DeviceStore()
    creds = store.load_credentials()

    async with DLNAClient() as dlna:
        server = await dlna.get_server(url)
        recording = await server.get_metadata(recording_id)
        resource = pick_resource(recording)
        if resource is None:
            print("No playable resource found", file=sys.stderr)
            sys.exit(1)

        target_url = resource.url

        # Try DTCP-IP streaming first
        loop = asyncio.get_event_loop()
        stop_event = asyncio.Event()
        try:
            writer = StreamWriter(loop, stop_event)
            async with DTCPClient(creds, srm=store.load_srm(), on_srm_update=store.save_srm) as client:
                chunks_received = False

                async def on_data(data: bytes) -> None:
                    nonlocal chunks_received
                    chunks_received = True
                    writer.write(data)

                stream_task = asyncio.ensure_future(client.stream(resource, on_data))
                stop_task = asyncio.ensure_future(stop_event.wait())
                done, pending = await asyncio.wait(
                    {stream_task, stop_task}, return_when=asyncio.FIRST_COMPLETED
                )
                for task in pending:
                    task.cancel()
                    try:
                        await task
                    except (asyncio.CancelledError, Exception):
                        pass
                if stop_event.is_set():
                    writer.close()
                    return  # Player closed; not an error
                # Propagate any exception from the stream task.
                await stream_task
            writer.close()
            return
        except BrokenPipeError:
            return  # Player closed; not an error
        except Exception as ex:
            msg = str(ex)
            if "Unsupported content encryption mode" in msg:
                pass  # Fall through to direct HTTP streaming below
            elif "media HTTP body ended before all data arrived" in msg or "Response payload is not completed" in msg:
                # Recorder closed early (often after a seek). Exit cleanly so
                # the player keeps the already-buffered portion instead of
                # aborting with a traceback.
                return
            else:
                print(f"DTCP stream failed: {ex}", file=sys.stderr)
                raise

        # Direct HTTP streaming for unsupported E-EMI (e.g., E-EMI 0x0)
        import urllib.request

        writer = StreamWriter(loop, stop_event)
        req = urllib.request.urlopen(target_url)
        try:
            while True:
                if stop_event.is_set():
                    break
                data = req.read(65536)
                if not data:
                    break
                writer.write(data)
        except BrokenPipeError:
            return  # Player closed; not an error
        finally:
            writer.close()


if __name__ == "__main__":
    asyncio.run(main())
