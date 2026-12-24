import { expect, it } from 'vitest';
import addresses from '../../native/mygo/internal/biz/testdata/subscription-addresses.json';
import { validSubscriptionURL } from '../../src/shared/subscription';

it('matches desktop subscription validation for public hosts, internal addresses and malformed links', () => {
  for (const value of addresses.valid) expect(validSubscriptionURL(value), value).toBe(true);
  for (const value of addresses.invalid) expect(validSubscriptionURL(value), value).toBe(false);
});
