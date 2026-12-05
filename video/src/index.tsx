import React from 'react';
import {Composition, registerRoot} from 'remotion';
import {Ad} from './Ad';
import {Calm} from './Calm';
import {Hook} from './Hook';

const Root: React.FC = () => (
  <>
    <Composition id="Main45" component={Ad} durationInFrames={1350} fps={30} width={1920} height={1080} />
    <Composition id="CalmTest" component={Calm} durationInFrames={270} fps={30} width={1920} height={1080} />
    <Composition id="HookTest" component={Hook} durationInFrames={180} fps={30} width={1920} height={1080} />
  </>
);

registerRoot(Root);
