// Lets the app bundle the location prover's files (see npm run build:prover).
const { getDefaultConfig } = require("expo/metro-config");

const config = getDefaultConfig(__dirname);
config.resolver.assetExts.push("wasm", "pk");

module.exports = config;
