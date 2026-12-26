import { network } from "hardhat";

async function main() {
  const { ethers } = await network.connect();
  const [deployer] = await ethers.getSigners();
  const net = await ethers.provider.getNetwork();

  const allowLocal = process.env.ALLOW_LOCAL_CHAIN === "true";
  const isSepolia = net.chainId === 11155111n;
  const isLocal = net.chainId === 31337n || net.chainId === 1337n;
  if (!isSepolia && !(allowLocal && isLocal)) {
    throw new Error(
      `Refusing to deploy: expected Sepolia chainId 11155111 (or local 31337/1337 with ALLOW_LOCAL_CHAIN=true), got ${net.chainId.toString()}`
    );
  }

  console.log("=== MerkleBatchRegistry deployment (MerkleBatchRegistry only) ===");
  console.log("Network chainId:", net.chainId.toString());
  console.log("Deployer:", deployer.address);

  const balance = await ethers.provider.getBalance(deployer.address);
  console.log("Deployer balance (wei):", balance.toString());
  console.log("Deployer balance (ETH):", ethers.formatEther(balance));

  // Constructor: no args. Sets owner=msg.sender and authorizedIssuers[msg.sender]=true.
  const MerkleBatchRegistry = await ethers.getContractFactory("MerkleBatchRegistry");
  const deployTx = await MerkleBatchRegistry.getDeployTransaction();
  const estimatedGas = await ethers.provider.estimateGas({ ...deployTx, from: deployer.address });
  const feeData = await ethers.provider.getFeeData();
  const gasPrice = feeData.maxFeePerGas ?? feeData.gasPrice ?? 0n;
  const estimatedCostWei = estimatedGas * gasPrice;
  console.log("Constructor args: (none)");
  console.log("Estimated gas:", estimatedGas.toString());
  console.log("Gas price (wei):", gasPrice.toString());
  console.log("Estimated cost (wei):", estimatedCostWei.toString());
  console.log("Estimated cost (ETH):", ethers.formatEther(estimatedCostWei));

  if (balance < estimatedCostWei) {
    throw new Error(`Insufficient balance for estimated deployment cost. Need ${estimatedCostWei.toString()} wei, have ${balance.toString()} wei`);
  }

  if (process.env.DRY_RUN === "true") {
    console.log("DRY_RUN=true; skipping broadcast.");
    return;
  }

  const contract = await MerkleBatchRegistry.deploy();
  await contract.waitForDeployment();

  const contractAddress = await contract.getAddress();
  const deploymentTx = contract.deploymentTransaction();
  const receipt = await deploymentTx?.wait();

  // Post-deploy read-only checks
  const owner = await contract.getOwner();
  const deployerAuthorized = await contract.isAuthorizedIssuer(deployer.address);
  const code = await ethers.provider.getCode(contractAddress);

  console.log("MerkleBatchRegistry deployed to:", contractAddress);
  console.log("Deploy tx hash:", receipt?.hash ?? deploymentTx?.hash ?? "(unknown)");
  console.log("Block:", receipt?.blockNumber?.toString() ?? "(unknown)");
  console.log("Gas used:", receipt?.gasUsed?.toString() ?? "(unknown)");
  console.log("Effective gas price (wei):", receipt?.gasPrice?.toString() ?? "(unknown)");
  console.log("owner():", owner);
  console.log("isAuthorizedIssuer(deployer):", deployerAuthorized);
  console.log("Bytecode present:", code !== "0x" && code.length > 2);

  const actualCostWei = receipt?.gasUsed && receipt?.gasPrice ? receipt.gasUsed * receipt.gasPrice : null;
  if (actualCostWei !== null) {
    console.log("Actual cost (wei):", actualCostWei.toString());
    console.log("Actual cost (ETH):", ethers.formatEther(actualCostWei));
  }

  const fs = await import("fs");
  const out = {
    network: isSepolia ? "sepolia" : `local-${net.chainId.toString()}`,
    chainId: Number(net.chainId),
    merkleBatchRegistry: contractAddress,
    deployer: deployer.address,
    deployTxHash: receipt?.hash ?? deploymentTx?.hash ?? null,
    blockNumber: receipt?.blockNumber ?? null,
    gasUsed: receipt?.gasUsed?.toString() ?? null,
    effectiveGasPriceWei: receipt?.gasPrice?.toString() ?? null,
    actualCostWei: actualCostWei?.toString() ?? null,
    deployedAt: new Date().toISOString(),
    constructorArgs: [],
    owner,
    deployerAuthorized,
    bytecodePresent: code !== "0x" && code.length > 2,
    note: "MerkleBatchRegistry only. CryptoVault/DataProofRegistryV2 NOT redeployed."
  };
  const outName = isSepolia ? "deployed-merkle-batch-sepolia.json" : "deployed-merkle-batch-local.json";
  fs.writeFileSync(outName, JSON.stringify(out, null, 2));
  console.log("Saved:", outName);
}

main().catch((error) => {
  console.error(error);
  process.exitCode = 1;
});
