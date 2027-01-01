import base from '../playwright.config.mjs';
export default { ...base, testDir: '.', testMatch: new RegExp(process.env.SPEC || "inputs\\.spec\\.mjs"), reporter: 'list', globalSetup: '../global-setup.mjs', use: { ...base.use, trace: 'off', video: 'off', reducedMotion: 'reduce' } };
