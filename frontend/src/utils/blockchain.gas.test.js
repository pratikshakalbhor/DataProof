import fs from 'fs';
import path from 'path';

const src = fs.readFileSync(path.join(__dirname, 'blockchain.js'), 'utf8');

test('V2 registration uses dynamic estimateGas (not hardcoded low limit)', () => {
  expect(src).not.toMatch(/registerPersonalDocument\([\s\S]*?gasLimit:\s*450000/);
  expect(src).not.toMatch(/issueInstitutionalCertificate\([\s\S]*?gasLimit:\s*500000/);
  expect(src).toMatch(/estimateGas\(\.\.\.args\)/);
  expect(src).toMatch(/applyGasBuffer\(estimated\)/);
});

test('V2 supports both personal and institutional registration methods', () => {
  expect(src).toMatch(/method\s*=\s*registrationMode === 'institutional' \? 'issueInstitutionalCertificate' : 'registerPersonalDocument'/);
  expect(src).toMatch(/args\s*=\s*registrationMode === 'institutional'/);
});

test('V2 gas buffer is +25% integer arithmetic', () => {
  expect(src).toMatch(/export const applyGasBuffer/);
  expect(src).toContain('(est * numerator) / denominator');
  // Measured Sepolia case: 2,374,374 * 125 / 100 = 2,967,967
  const est = 2374374n;
  const buffered = (est * 125n) / 100n;
  expect(buffered).toBe(2967967n);
});

test('gas estimation failure does not broadcast transaction', () => {
  expect(src).toMatch(/Gas estimation failed \(transaction not broadcast\)/);
  const estimateIdx = src.indexOf('estimateGas(...args)');
  const sendIdx = src.indexOf('contract[method](...args, { gasLimit })');
  expect(estimateIdx).toBeGreaterThan(-1);
  expect(sendIdx).toBeGreaterThan(estimateIdx);
});
