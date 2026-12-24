import { network } from "hardhat";

async function main() {
  const { ethers } = await network.connect();
  const [deployer] = await ethers.getSigners();

  console.log("Deploying with account:", deployer.address);

  const FileRegistry = await ethers.getContractFactory("FileRegistry");
  const registry = await FileRegistry.deploy();
  await registry.waitForDeployment();
  const registryAddr = await registry.getAddress();
  console.log("FileRegistry deployed to:", registryAddr);

  const CryptoVault = await ethers.getContractFactory("CryptoVault");
  const vault = await CryptoVault.deploy();
  await vault.waitForDeployment();
  const vaultAddr = await vault.getAddress();
  console.log("CryptoVault deployed to:", vaultAddr);

  // Write addresses to a file for backend config
  const fs = await import("fs");
  const addresses = {
    fileRegistry: registryAddr,
    cryptoVault: vaultAddr,
    deployer: deployer.address,
  };
  fs.writeFileSync("deployed-addresses.json", JSON.stringify(addresses, null, 2));
  console.log("Addresses saved to deployed-addresses.json");
}

main().catch((error) => {
  console.error(error);
  process.exitCode = 1;
});