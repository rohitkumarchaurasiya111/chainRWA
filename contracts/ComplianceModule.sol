// SPDX-License-Identifier: MIT
pragma solidity ^0.8.20;

import "./IComplianceModule.sol";
import "./IIdentityRegistry.sol";

/**
 * @title ComplianceModule
 * @dev Pluggable regulatory compliance engine enforcing investor eligibility and sanctions checks.
 */
contract ComplianceModule is IComplianceModule {
    address public owner;
    IIdentityRegistry public identityRegistry;

    mapping(uint16 => bool) public sanctionedCountries;
    mapping(address => bool) public sanctionedAddresses;

    event SanctionedCountryUpdated(uint16 country, bool isSanctioned);
    event SanctionedAddressUpdated(address target, bool isSanctioned);
    event IdentityRegistryUpdated(address newRegistry);

    modifier onlyOwner() {
        require(msg.sender == owner, "ComplianceModule: caller is not the owner");
        _;
    }

    constructor(address _identityRegistry) {
        require(_identityRegistry != address(0), "ComplianceModule: zero address registry");
        owner = msg.sender;
        identityRegistry = IIdentityRegistry(_identityRegistry);
    }

    function setIdentityRegistry(address _identityRegistry) external onlyOwner {
        require(_identityRegistry != address(0), "ComplianceModule: zero address registry");
        identityRegistry = IIdentityRegistry(_identityRegistry);
        emit IdentityRegistryUpdated(_identityRegistry);
    }

    function setCountrySanction(uint16 country, bool isSanctioned) external onlyOwner {
        sanctionedCountries[country] = isSanctioned;
        emit SanctionedCountryUpdated(country, isSanctioned);
    }

    function setAddressSanction(address target, bool isSanctioned) external onlyOwner {
        sanctionedAddresses[target] = isSanctioned;
        emit SanctionedAddressUpdated(target, isSanctioned);
    }

    function canTransfer(address from, address to, uint256 /* amount */) external view override returns (bool) {
        if (sanctionedAddresses[from] || sanctionedAddresses[to]) {
            return false;
        }

        if (!identityRegistry.isVerified(from) || !identityRegistry.isVerified(to)) {
            return false;
        }

        IIdentityRegistry.InvestorClaim memory fromClaim = identityRegistry.getClaim(from);
        IIdentityRegistry.InvestorClaim memory toClaim = identityRegistry.getClaim(to);

        if (sanctionedCountries[fromClaim.country] || sanctionedCountries[toClaim.country]) {
            return false;
        }

        return true;
    }

    function canMint(address to, uint256 /* amount */) external view override returns (bool) {
        if (sanctionedAddresses[to]) {
            return false;
        }
        if (!identityRegistry.isVerified(to)) {
            return false;
        }
        IIdentityRegistry.InvestorClaim memory claim = identityRegistry.getClaim(to);
        if (sanctionedCountries[claim.country]) {
            return false;
        }
        return true;
    }

    function canBurn(address from, uint256 /* amount */) external view override returns (bool) {
        if (sanctionedAddresses[from]) {
            return false;
        }
        return true;
    }
}
