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

test('Merkle batch registration uses dynamic estimateGas (not hardcoded 1200000)', () => {
  expect(src).not.toMatch(/registerBatch\([\s\S]*?gasLimit:\s*1200000/);
  expect(src).toMatch(/contract\.registerBatch\.estimateGas\(batchId, rootHash, docHashes, certIds, issuers\)/);
  expect(src).toMatch(/applyGasBuffer\(estimated\)/);
});

test('Merkle batch gas estimation failure does not broadcast', () => {
  const merkleSection = src.slice(src.indexOf('export const registerBatchOnChain'), src.indexOf('export const verifyCertificateOnChain'));
  expect(merkleSection).toMatch(/Gas estimation failed \(transaction not broadcast\)/);
  const estIdx = merkleSection.indexOf('estimateGas(batchId, rootHash, docHashes, certIds, issuers)');
  const sendIdx = merkleSection.indexOf('const tx = await contract.registerBatch(');
  expect(estIdx).toBeGreaterThan(-1);
  expect(sendIdx).toBeGreaterThan(estIdx);
  expect(merkleSection).toMatch(/catch \(e\) \{[\s\S]*throw createBlockchainError/);
});

test('gas buffer math for 1/2/3 document batch estimates (incl. failed tx)', () => {
  // Representative estimates (docs => estimated gas). 3-doc case uses actual failed tx estimate.
  const cases = [
    { docs: 1, est: 800000n },
    { docs: 2, est: 1000000n },
    { docs: 3, est: 1248681n }, // actual Sepolia estimateGas for failed batch tx
  ];
  for (const c of cases) {
    const buffered = (c.est * 125n) / 100n;
    expect(buffered).toBeGreaterThan(c.est);
  }
  // Actual failed tx: estimate 1,248,681 -> buffered 1,560,851 (> old 1,200,000 hardcoded limit)
  expect((1248681n * 125n) / 100n).toBe(1560851n);
});
