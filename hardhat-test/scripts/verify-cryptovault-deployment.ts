import { network } from "hardhat";

type Json = Record<string, unknown>;

const EXPECTED_SELECTORS = {
  sealFile: "0x3f2825c6", // sealFile(string,string,string,string,string,string,string,uint256)
  isAuthorizedUploader: "0xebb3faeb", // isAuthorizedUploader(address)
  isAuthorizedIssuer: "0x31ba1966", // isAuthorizedIssuer(address)
  sealIssuerCertificate: "0xae340152",
  getFile: "0xe0876aa8",
  owner: "0x8da5cb5b",
  getOwner: "0x893d20e8",
  authorizedUploaders: "0xcc7ac3b6",
};

function hasSelector(code: string, selector: string): boolean {
  return code.toLowerCase().includes(selector.toLowerCase().replace(/^0x/, ""));
}

async function main() {
  const { ethers } = await network.connect();
  const net = await ethers.provider.getNetwork();
  const address = process.env.CRYPTO_VAULT_ADDRESS || process.argv[2];
  if (!address) {
    throw new Error("Provide contract address via CRYPTO_VAULT_ADDRESS env var or as CLI arg (CRYPTO_VAULT_ADDRESS=0x... npx hardhat run ...)");
  }

  const expectSepolia = process.env.EXPECT_SEPOLIA !== "false"; // default true for real verification
  console.log("=== CryptoVault read-only deployment verification ===");
  console.log("Network chainId:", net.chainId.toString());
  console.log("Address:", address);
  console.log("Expect Sepolia:", expectSepolia);

  const code = await ethers.provider.getCode(address);
  console.log("Has bytecode:", code !== "0x");
  console.log("Bytecode length:", code.length);
  if (code === "0x") throw new Error("No contract bytecode at address");

  const selectorResults: Json = {};
  for (const [name, sel] of Object.entries(EXPECTED_SELECTORS)) {
    selectorResults[name] = { selector: sel, present: hasSelector(code, sel) };
  }
  console.log("Selector checks:");
  for (const [name, v] of Object.entries(selectorResults)) {
    const r = v as { selector: string; present: boolean };
    console.log(` - ${name} (${r.selector}): ${r.present ? "PASS" : "MISSING"}`);
  }

  const vault = await ethers.getContractAt("CryptoVault", address);

  // Read-only calls
  const owner = await vault.owner();
  console.log("owner():", owner);

  // isAuthorizedUploader should return bool (not revert) on correct contract
  const ownerAuthorized = await vault.isAuthorizedUploader(owner);
  console.log("isAuthorizedUploader(owner):", ownerAuthorized);

  // Also check mapping getter (present on old+new)
  const ownerAuthorizedMapping = await vault.authorizedUploaders(owner);
  console.log("authorizedUploaders(owner):", ownerAuthorizedMapping);

  // interface sanity: ensure sealFile function exists in ABI binding
  const sealFn = vault.interface.getFunction("sealFile");
  console.log("ABI sealFile selector:", sealFn?.selector);
  console.log("ABI sealFile signature:", sealFn?.format());

  const missing = Object.entries(selectorResults)
    .filter(([, v]) => !(v as { present: boolean }).present)
    .map(([k]) => k);

  const chainOk = expectSepolia ? net.chainId === 11155111n : true;
  const summary = {
    chainId: net.chainId.toString(),
    address,
    hasBytecode: code !== "0x",
    chainOk,
    owner,
    ownerAuthorized,
    ownerAuthorizedMapping,
    abiSealFileSelector: sealFn?.selector ?? null,
    missingSelectors: missing,
    pass: code !== "0x" && chainOk && missing.length === 0 && ownerAuthorized === true,
  };
  console.log("SUMMARY:", JSON.stringify(summary));
  if (!summary.pass) {
    throw new Error("Verification failed: " + JSON.stringify(summary));
  }
  console.log("PASS: contract is compatible with current CryptoVault interface.");
}

main().catch((error) => {
  console.error(error);
  process.exitCode = 1;
});
