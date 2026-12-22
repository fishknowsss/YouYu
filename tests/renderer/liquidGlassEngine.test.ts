// @vitest-environment jsdom

import { afterEach, describe, expect, it, vi } from 'vitest';

function createMockWebGL2Context() {
  return {
    VERTEX_SHADER: 0x8b31,
    FRAGMENT_SHADER: 0x8b30,
    LINK_STATUS: 0x8b82,
    COMPILE_STATUS: 0x8b81,
    ARRAY_BUFFER: 0x8892,
    STATIC_DRAW: 0x88e4,
    FLOAT: 0x1406,
    TEXTURE_2D: 0x0de1,
    TEXTURE_WRAP_S: 0x2802,
    TEXTURE_WRAP_T: 0x2803,
    CLAMP_TO_EDGE: 0x812f,
    TEXTURE_MAG_FILTER: 0x2800,
    TEXTURE_MIN_FILTER: 0x2801,
    LINEAR: 0x2601,
    LINEAR_MIPMAP_LINEAR: 0x2703,
    RGBA: 0x1908,
    UNSIGNED_BYTE: 0x1401,
    TEXTURE0: 0x84c0,
    TEXTURE3: 0x84c3,
    UNPACK_FLIP_Y_WEBGL: 0x9240,
    UNPACK_PREMULTIPLY_ALPHA_WEBGL: 0x9241,
    createShader: vi.fn(() => ({})),
    shaderSource: vi.fn(),
    compileShader: vi.fn(),
    createProgram: vi.fn(() => ({})),
    attachShader: vi.fn(),
    linkProgram: vi.fn(),
    getProgramParameter: vi.fn(() => true),
    getShaderParameter: vi.fn(() => true),
    useProgram: vi.fn(),
    createBuffer: vi.fn(() => ({})),
    bindBuffer: vi.fn(),
    bufferData: vi.fn(),
    getAttribLocation: vi.fn(() => 0),
    enableVertexAttribArray: vi.fn(),
    vertexAttribPointer: vi.fn(),
    createTexture: vi.fn(() => ({})),
    bindTexture: vi.fn(),
    texImage2D: vi.fn(),
    texParameteri: vi.fn(),
    generateMipmap: vi.fn(),
    activeTexture: vi.fn(),
    pixelStorei: vi.fn(),
    getUniformLocation: vi.fn(() => ({})),
    uniform1i: vi.fn(),
    deleteTexture: vi.fn()
  };
}

function createMock2DContext() {
  return {
    clearRect: vi.fn(),
    fillRect: vi.fn(),
    getImageData: vi.fn(() => ({ data: new Uint8ClampedArray([255, 255, 255, 255]) })),
    setTransform: vi.fn(),
    drawImage: vi.fn()
  };
}

afterEach(() => {
  vi.restoreAllMocks();
  vi.unstubAllGlobals();
  vi.resetModules();
  document.body.replaceChildren();
});

describe('liquid-glass engine lifecycle and webglcontextlost cleanup', () => {
  it('does not attach a body subtree MutationObserver and cleans up observers, listeners, and views on webglcontextlost', async () => {
    const observedTargets: Array<{ target: Node; options?: MutationObserverInit }> = [];
    const disconnectSpies: Array<ReturnType<typeof vi.fn>> = [];

    vi.stubGlobal(
      'MutationObserver',
      class MockMutationObserver {
        disconnect = vi.fn();
        constructor(_cb: MutationCallback) {
          disconnectSpies.push(this.disconnect);
        }
        observe(target: Node, options?: MutationObserverInit) {
          observedTargets.push({ target, options });
        }
        takeRecords() {
          return [];
        }
      }
    );

    const mediaRemoveSpies: Array<ReturnType<typeof vi.fn>> = [];
    vi.stubGlobal('matchMedia', (query: string) => {
      const removeEventListener = vi.fn();
      mediaRemoveSpies.push(removeEventListener);
      return {
        media: query,
        matches: false,
        addEventListener: vi.fn(),
        removeEventListener
      };
    });

    const cancelRaf = vi.fn();
    vi.stubGlobal(
      'requestAnimationFrame',
      vi.fn(() => 42)
    );
    vi.stubGlobal('cancelAnimationFrame', cancelRaf);

    const glCanvases: HTMLCanvasElement[] = [];
    const gl = createMockWebGL2Context();
    const ctx2d = createMock2DContext();
    vi.spyOn(HTMLCanvasElement.prototype, 'getContext').mockImplementation(function (
      this: HTMLCanvasElement,
      type: string
    ) {
      if (type === 'webgl2') {
        glCanvases.push(this);
        return gl as unknown as WebGL2RenderingContext;
      }
      if (type === '2d') {
        return ctx2d as unknown as CanvasRenderingContext2D;
      }
      return null;
    });

    const windowSignals: AbortSignal[] = [];
    const origWindowAdd = window.addEventListener.bind(window);
    vi.spyOn(window, 'addEventListener').mockImplementation((type, listener, options) => {
      if (typeof options === 'object' && options?.signal) {
        windowSignals.push(options.signal);
      }
      return origWindowAdd(type, listener, options);
    });

    const { getGlassEngine } = await import('../../src/renderer/desktop/liquid-glass/engine');
    const engine = getGlassEngine();
    expect(engine).not.toBeNull();

    // Must observe ONLY documentElement, NEVER document.body with subtree: true
    expect(observedTargets).toHaveLength(1);
    expect(observedTargets[0]?.target).toBe(document.documentElement);
    expect(observedTargets[0]?.options?.subtree).toBeFalsy();
    expect(windowSignals.length).toBeGreaterThan(0);

    const viewCanvas = document.createElement('canvas');
    const host = document.createElement('div');
    host.append(viewCanvas);
    document.body.append(host);
    const lost = vi.fn();
    const viewCtx = createMock2DContext();
    engine!.add({
      canvas: viewCanvas,
      ctx: viewCtx as unknown as CanvasRenderingContext2D,
      dirty: true,
      visible: true,
      step: () => false,
      lens: () => null,
      lost
    });

    expect(glCanvases).toHaveLength(1);
    glCanvases[0]!.dispatchEvent(new Event('webglcontextlost'));

    expect(lost).toHaveBeenCalledOnce();
    expect(cancelRaf).toHaveBeenCalledWith(42);
    expect(disconnectSpies[0]).toHaveBeenCalledOnce();
    expect(windowSignals.every((s) => s.aborted)).toBe(true);
    expect(mediaRemoveSpies.some((fn) => fn.mock.calls.length > 0)).toBe(true);
    expect(glCanvases[0]!.width).toBe(0);
    expect(glCanvases[0]!.height).toBe(0);

    // Subsequent engine creation works after context loss reset the singleton
    const recreated = getGlassEngine();
    expect(recreated).not.toBeNull();
    expect(recreated).not.toBe(engine);
  });
});
