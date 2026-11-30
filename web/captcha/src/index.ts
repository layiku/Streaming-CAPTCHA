/**
 * LSDC CAPTCHA client.
 * Establishes a WebRTC connection to the LSDC server, streams the challenge
 * video to a <canvas>, collects click + behavioral data, and resolves with
 * the server's VerifyResult.
 */

// ---------------------------------------------------------------------------
// Wire types (must match internal/webrtc/types.go)
// ---------------------------------------------------------------------------

interface SessionMeta {
  type: "challenge";
  sessionID: string;
  nonce: string;
  targetFrame: number;
  poolEpoch: number;
}

interface BehavioralSample {
  t: number;
  x: number;
  y: number;
  eventType: string;
}

interface VerifyMessage {
  type: "response";
  nonce: string;
  reportedFrame: number;
  clickX: number;
  clickY: number;
  timingSamples: number[];
  behavioral: BehavioralSample[];
}

export interface VerifyResult {
  type: "result";
  pass: boolean;
  token: string;
  reason: string;
  escalate: boolean;
}

// ---------------------------------------------------------------------------
// solveCaptcha
// ---------------------------------------------------------------------------

/**
 * Render the LSDC CAPTCHA challenge into `container` and return the server's
 * VerifyResult once the user has clicked.  The promise rejects if the
 * connection fails or the session expires before a response is received.
 *
 * @param container  Host element; a <canvas> + overlay are appended to it.
 * @param offerURL   URL of the POST /offer endpoint (default: "/offer").
 */
export async function solveCaptcha(
  container: HTMLElement,
  offerURL = "/offer"
): Promise<VerifyResult> {
  // -----------------------------------------------------------------------
  // Canvas setup
  // -----------------------------------------------------------------------
  const canvas = document.createElement("canvas");
  canvas.width = 320;
  canvas.height = 240;
  canvas.style.cursor = "crosshair";
  container.appendChild(canvas);
  const ctx = canvas.getContext("2d")!;

  // -----------------------------------------------------------------------
  // WebRTC setup
  // -----------------------------------------------------------------------
  const pc = new RTCPeerConnection();

  // Include m=application in the offer so the server can open a DataChannel.
  const probeChannel = pc.createDataChannel("probe");

  // Receive the H.264 video stream and render to canvas.
  const videoEl = document.createElement("video");
  videoEl.autoplay = true;
  videoEl.muted = true;
  videoEl.playsInline = true;

  pc.ontrack = (ev) => {
    if (ev.track.kind === "video") {
      videoEl.srcObject = ev.streams[0] ?? new MediaStream([ev.track]);
    }
  };

  // Render video frames to canvas and track the real 10 FPS video frame index
  // rather than incrementing on 60/120 Hz requestAnimationFrame ticks.
  let frameIndex = 0;
  let animId = 0;
  let streamStartMs = 0;
  let rvfcId = 0;

  type VideoWithRVFC = HTMLVideoElement & {
    requestVideoFrameCallback?: (cb: () => void) => number;
    cancelVideoFrameCallback?: (id: number) => void;
  };
  const rvfcVideo = videoEl as VideoWithRVFC;
  const hasRVFC = typeof rvfcVideo.requestVideoFrameCallback === "function";

  const onVideoFrame = () => {
    frameIndex++;
    if (rvfcVideo.requestVideoFrameCallback) {
      rvfcId = rvfcVideo.requestVideoFrameCallback(onVideoFrame);
    }
  };

  const renderLoop = () => {
    if (videoEl.readyState >= videoEl.HAVE_CURRENT_DATA) {
      ctx.drawImage(videoEl, 0, 0, canvas.width, canvas.height);
      if (!hasRVFC) {
        const now = performance.now();
        if (streamStartMs === 0) {
          streamStartMs = now;
        }
        frameIndex = Math.floor((now - streamStartMs) / 100);
      }
    }
    animId = requestAnimationFrame(renderLoop);
  };
  videoEl.onplay = () => {
    if (hasRVFC && rvfcVideo.requestVideoFrameCallback) {
      rvfcId = rvfcVideo.requestVideoFrameCallback(onVideoFrame);
    }
    renderLoop();
  };

  // -----------------------------------------------------------------------
  // Behavioral tracking
  // -----------------------------------------------------------------------
  const behavioral: BehavioralSample[] = [];
  const timingSamples: number[] = [];
  let lastMoveTime = 0;

  const onMouseMove = (e: MouseEvent) => {
    const now = Date.now();
    const rect = canvas.getBoundingClientRect();
    behavioral.push({
      t: now,
      x: (e.clientX - rect.left) / canvas.width,
      y: (e.clientY - rect.top) / canvas.height,
      eventType: "move",
    });
    if (lastMoveTime > 0) {
      timingSamples.push(now - lastMoveTime);
    }
    lastMoveTime = now;
  };
  canvas.addEventListener("mousemove", onMouseMove);

  // -----------------------------------------------------------------------
  // Promise resolution wiring
  // -----------------------------------------------------------------------
  return new Promise<VerifyResult>((resolve, reject) => {
    let meta: SessionMeta | null = null;
    let dc: RTCDataChannel | null = null;

    const cleanup = () => {
      cancelAnimationFrame(animId);
      if (rvfcId && rvfcVideo.cancelVideoFrameCallback) {
        rvfcVideo.cancelVideoFrameCallback(rvfcId);
      }
      canvas.removeEventListener("mousemove", onMouseMove);
      probeChannel.close();
      pc.close();
    };

    // Receive the server-initiated DataChannel ("captcha").
    pc.ondatachannel = (ev) => {
      dc = ev.channel;

      dc.onmessage = (msgEv) => {
        try {
          const payload = JSON.parse(msgEv.data as string) as
            | SessionMeta
            | VerifyResult;

          if (payload.type === "challenge") {
            meta = payload as SessionMeta;
          } else if (payload.type === "result") {
            cleanup();
            resolve(payload as VerifyResult);
          }
        } catch {
          // ignore parse errors
        }
      };

      dc.onerror = () => {
        cleanup();
        reject(new Error("DataChannel error"));
      };
    };

    // Click handler: send VerifyMessage.
    canvas.addEventListener(
      "click",
      (e: MouseEvent) => {
        if (!meta || !dc || dc.readyState !== "open") return;

        const rect = canvas.getBoundingClientRect();
        behavioral.push({
          t: Date.now(),
          x: (e.clientX - rect.left) / canvas.width,
          y: (e.clientY - rect.top) / canvas.height,
          eventType: "click",
        });

        const msg: VerifyMessage = {
          type: "response",
          nonce: meta.nonce,
          reportedFrame: frameIndex,
          clickX: (e.clientX - rect.left) / canvas.width,
          clickY: (e.clientY - rect.top) / canvas.height,
          timingSamples: [...timingSamples],
          behavioral: [...behavioral],
        };
        dc.send(JSON.stringify(msg));
      },
      { once: true }
    );

    // -----------------------------------------------------------------------
    // SDP offer / answer exchange
    // -----------------------------------------------------------------------
    (async () => {
      try {
        const offer = await pc.createOffer();
        await pc.setLocalDescription(offer);

        // Wait for ICE gathering to complete.
        await new Promise<void>((res) => {
          if (pc.iceGatheringState === "complete") {
            res();
          } else {
            pc.onicegatheringstatechange = () => {
              if (pc.iceGatheringState === "complete") res();
            };
          }
        });

        const resp = await fetch(offerURL, {
          method: "POST",
          headers: { "Content-Type": "application/json" },
          body: JSON.stringify(pc.localDescription),
        });
        if (!resp.ok) {
          throw new Error(`POST /offer failed: ${resp.status}`);
        }

        const answer = (await resp.json()) as RTCSessionDescriptionInit;
        await pc.setRemoteDescription(answer);
      } catch (err) {
        cleanup();
        reject(err instanceof Error ? err : new Error(String(err)));
      }
    })();
  });
}
