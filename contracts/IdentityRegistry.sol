// SPDX-License-Identifier: MIT
pragma solidity ^0.8.20;

import "./IIdentityRegistry.sol";

/**
 * @title IdentityRegistry
 * @dev Implementation of the on-chain identity and compliance claim registry.
 */
contract IdentityRegistry is IIdentityRegistry {
    address public owner;
    mapping(address => InvestorClaim) private _claims;

    modifier onlyOwner() {
        require(msg.sender == owner, "IdentityRegistry: caller is not the owner");
        _;
    }

    constructor() {
        owner = msg.sender;
    }

    function transferOwnership(address newOwner) external onlyOwner {
        require(newOwner != address(0), "IdentityRegistry: zero address");
        owner = newOwner;
    }

    function registerIdentity(address investor, InvestorClaim calldata claim) external override onlyOwner {
        require(investor != address(0), "IdentityRegistry: invalid investor address");
        require(claim.isKYCVerified, "IdentityRegistry: KYC must be verified");
        require(claim.expirationTimestamp > block.timestamp, "IdentityRegistry: claim expired");

        _claims[investor] = claim;
        emit IdentityRegistered(investor, claim.country, claim.investorTier, claim.expirationTimestamp);
    }

    function revokeIdentity(address investor) external override onlyOwner {
        require(_claims[investor].isKYCVerified, "IdentityRegistry: identity not registered");
        delete _claims[investor];
        emit IdentityRevoked(investor);
    }

    function isVerified(address investor) external view override returns (bool) {
        InvestorClaim memory claim = _claims[investor];
        return claim.isKYCVerified && claim.expirationTimestamp > block.timestamp;
    }

    function getClaim(address investor) external view override returns (InvestorClaim memory) {
        return _claims[investor];
    }
}
