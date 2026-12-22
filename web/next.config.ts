import type { NextConfig } from 'next';
import {sourceHash} from './scripts/source-hash.mjs';
const config: NextConfig = {
  output: 'export',
  generateBuildId:async()=>sourceHash(),
  webpack(config, { dev, isServer }) {
    // Next's generated client entry loaders include the absolute checkout path.
    // Assign ids in graph order so identical checkouts export identical files.
    if (!dev && !isServer) config.optimization.moduleIds = 'natural';
    return config;
  },
  images: { unoptimized: true },
  poweredByHeader: false,
};
export default config;
