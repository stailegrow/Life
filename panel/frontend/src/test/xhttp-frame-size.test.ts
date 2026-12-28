import { describe, expect, it } from 'vitest';
import { H2MaxFrameSizeSchema, XHttpStreamSettingsSchema } from '@/schemas/protocols/stream/xhttp';
import { normalizeXhttpForWire } from '@/lib/xray/stream-wire-normalize';

describe('XHTTP HTTP/2 frame size', () => {
  it.each([16384, 1048576, 16777215, null, undefined])('accepts %s', (v) => {
    expect(H2MaxFrameSizeSchema.safeParse(v).success).toBe(true);
  });
  it.each([0, 16383, 16777216, 16384.5, '16384'])('rejects %s', (v) => {
    expect(H2MaxFrameSizeSchema.safeParse(v).success).toBe(false);
  });
  it('flattens wrapped stored XHTTP with core precedence', () => {
    const raw = { path: '/outer', mode: 'auto', h2Params: { MaxReadFrameSize: 1048576 }, extra: { path: '/inner', h2Params: { maxReadFrameSize: 16384, PingTimeout: 5 } } };
    expect(XHttpStreamSettingsSchema.parse(raw)).toMatchObject({path:'/outer',mode:'auto',h2Params:{MaxReadFrameSize:16384,PingTimeout:5}});
    expect(normalizeXhttpForWire(raw, 'outbound')).not.toHaveProperty('extra');
  });
  it('does not inject defaults into old profiles', () => {
    expect(XHttpStreamSettingsSchema.parse({}).h2Params).toBeUndefined();
    expect(normalizeXhttpForWire({ h2Params: { MaxReadFrameSize: null } }, 'outbound')).not.toHaveProperty('h2Params');
  });
  it('preserves other fields and matches Go decoding of legacy case variants', () => {
    const raw = { h2Params: { MaxReadFrameSize: 1048576, maxReadFrameSize: 16384, PingTimeout: 5 }, downloadSettings: { host: 'fixture' } };
    const hydrated = XHttpStreamSettingsSchema.parse(raw);
    expect(hydrated.h2Params).toEqual({ MaxReadFrameSize: 16384, PingTimeout: 5 });
    expect(normalizeXhttpForWire(hydrated, 'inbound')).toMatchObject({ h2Params: { MaxReadFrameSize: 16384, PingTimeout: 5 }, downloadSettings: {host:'fixture'} });
    expect(normalizeXhttpForWire({ h2Params: { PingTimeout: 5, MaxReadFrameSize: null } }, 'outbound')).toMatchObject({ h2Params: { PingTimeout: 5 } });
  });
});
