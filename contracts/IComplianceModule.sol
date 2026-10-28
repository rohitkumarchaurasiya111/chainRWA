// SPDX-License-Identifier: MIT
pragma solidity ^0.8.20;

/**
 * @title IComplianceModule
 * @dev Interface for pluggable regulatory and compliance verification rules.
 */
interface IComplianceModule {
    function canTransfer(address from, address to, uint256 amount) external view returns (bool);
    function canMint(address to, uint256 amount) external view returns (bool);
    function canBurn(address from, uint256 amount) external view returns (bool);
}
