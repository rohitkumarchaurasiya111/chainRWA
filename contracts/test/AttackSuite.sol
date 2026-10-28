// SPDX-License-Identifier: MIT
pragma solidity ^0.8.20;

import "../RWAToken.sol";
import "../ComplianceModule.sol";
import "../IdentityRegistry.sol";

/**
 * @title MaliciousBypassWrapper
 * @dev Attempts to siphon RWA tokens from legitimate holders to unverified addresses,
 * or bypass KYC by proxying transfers through an unverified intermediary contract.
 */
contract MaliciousBypassWrapper {
    RWAToken public immutable targetToken;

    constructor(address _targetToken) {
        targetToken = RWAToken(_targetToken);
    }

    // Attempt to transfer tokens out of victim to attacker using unverified proxy wrapper
    function attemptSiphon(address victim, address attacker, uint256 amount) external returns (bool) {
        return targetToken.transferFrom(victim, attacker, amount);
    }

    // Attempt direct transfer from this unverified contract to an unverified recipient
    function attemptDirectTransfer(address recipient, uint256 amount) external returns (bool) {
        return targetToken.transfer(recipient, amount);
    }
}

/**
 * @title ReentrantAttacker
 * @dev Probes for reentrancy vulnerabilities by attempting to re-enter RWAToken or ComplianceModule
 * during the execution of a transfer or claim verification.
 */
contract ReentrantAttacker {
    RWAToken public targetToken;
    ComplianceModule public compliance;
    bool public isAttacking;
    uint256 public reentrantCalls;

    constructor(address _targetToken, address _compliance) {
        targetToken = RWAToken(_targetToken);
        compliance = ComplianceModule(_compliance);
    }

    function triggerAttack(address to, uint256 amount) external {
        isAttacking = true;
        reentrantCalls = 0;
        targetToken.transfer(to, amount);
    }

    // Malicious fallback attempting recursive reentrancy back into RWAToken
    fallback() external payable {
        if (isAttacking && reentrantCalls < 2) {
            reentrantCalls++;
            // Attempt to re-enter transfer
            targetToken.transfer(msg.sender, 1);
        }
    }

    receive() external payable {
        if (isAttacking && reentrantCalls < 2) {
            reentrantCalls++;
            targetToken.transfer(msg.sender, 1);
        }
    }
}

/**
 * @title UnauthorizedClawbackAttacker
 * @dev Non-admin contract attempting to hijack issuer administrative functions:
 * recoveryTransfer (lost-key clawback), freezeAddress, and mint.
 */
contract UnauthorizedClawbackAttacker {
    RWAToken public targetToken;

    constructor(address _targetToken) {
        targetToken = RWAToken(_targetToken);
    }

    function attackRecovery(address victim, address attacker) external returns (bool) {
        return targetToken.recoveryTransfer(victim, attacker);
    }

    function attackFreeze(address target) external {
        targetToken.freezeAddress(target, true);
    }

    function attackMint(address to, uint256 amount) external returns (bool) {
        return targetToken.mint(to, amount);
    }
}
